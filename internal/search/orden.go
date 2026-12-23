package search

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/diegoparras/searchgirl/internal/searx"
)

// DefaultFamilias agrupa los motores que comparten índice: DuckDuckGo y Yahoo
// muestran resultados de Bing, Startpage los de Google. Un motor que no está
// en ninguna familia es su propia familia.
const DefaultFamilias = "google:google,startpage;bing:bing,duckduckgo,yahoo;brave:brave,braveapi"

// ParseFamilias lee "familia:motor,motor;familia:motor" y devuelve motor (en
// minúsculas) → familia. Vacío usa def; "-" es ninguna familia (cada motor
// cuenta solo).
func ParseFamilias(s, def string) map[string]string {
	s = strings.TrimSpace(s)
	if s == "" {
		s = def
	}
	out := map[string]string{}
	if s == "-" {
		return out
	}
	for _, grupo := range strings.Split(s, ";") {
		fam, motores, ok := strings.Cut(grupo, ":")
		fam = strings.ToLower(strings.TrimSpace(fam))
		if !ok || fam == "" {
			continue
		}
		for _, m := range lowerAll(ParseEngineList(motores, "-")) {
			out[m] = fam
		}
	}
	return out
}

// familiaDe dice a qué familia pertenece un motor. Un nombre cubre sus
// variantes ("google" cubre "google cse" y "brave" cubre "brave.news"); si
// varios nombres sirven, gana el más largo.
func familiaDe(motor string, fam map[string]string) string {
	motor = strings.ToLower(motor)
	mejor, largo := motor, -1
	for m, f := range fam {
		if (motor == m || strings.HasPrefix(motor, m+" ") || strings.HasPrefix(motor, m+".")) && len(m) > largo {
			mejor, largo = f, len(m)
		}
	}
	return mejor
}

// porFamilias recalcula el puntaje para que cada familia de índice cuente una
// vez: puntaje × familias ÷ motores. Devuelve un slice nuevo ordenado (los
// empates conservan el orden de SearXNG) con los puestos renumerados; no toca
// rs, que puede estar camino a la memoria.
func porFamilias(rs []searx.Result, fam map[string]string) []searx.Result {
	out := append([]searx.Result(nil), rs...)
	for i := range out {
		if len(out[i].Engines) == 0 {
			continue
		}
		vistas := map[string]bool{}
		for _, e := range out[i].Engines {
			vistas[familiaDe(e, fam)] = true
		}
		out[i].Score = out[i].Score * float64(len(vistas)) / float64(len(out[i].Engines))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	for i := range out {
		out[i].Rank = i + 1
	}
	return out
}

// pesoFlojo es cuánto vale el puntaje de lo que trajeron sólo motores flojos.
// Con 0,2, lo primero de un motor flojo empata con el quinto de uno bueno.
const pesoFlojo = 0.2

// bajarFlojos baja lo que trajeron sólo motores flojos. Si otro motor
// coincide, el resultado no pierde nada: por eso no sirve el weight de
// SearXNG, que castiga también las coincidencias. Devuelve un slice nuevo
// ordenado y con los puestos renumerados; no toca rs, que puede estar camino
// a la memoria.
func bajarFlojos(rs []searx.Result, flojos []string) []searx.Result {
	out := append([]searx.Result{}, rs...)
	if len(flojos) == 0 {
		return out
	}
	flojo := map[string]bool{}
	for _, m := range flojos {
		flojo[strings.ToLower(m)] = true
	}
	for i := range out {
		solo := len(out[i].Engines) > 0
		for _, e := range out[i].Engines {
			solo = solo && flojo[strings.ToLower(e)]
		}
		if solo {
			out[i].Score *= pesoFlojo
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	for i := range out {
		out[i].Rank = i + 1
	}
	return out
}

// Ordenes son los valores válidos de orden.
var Ordenes = []string{"searxng", "familias", "modelo"}

// ordenDe valida el orden pedido (sin distinguir mayúsculas) y aplica el de
// fábrica si viene vacío.
func (s *Service) ordenDe(pedido string) (string, error) {
	o := strings.ToLower(strings.TrimSpace(pedido))
	if o == "" {
		o = strings.ToLower(s.OrdenDefault)
	}
	if o == "" {
		o = "searxng"
	}
	for _, v := range Ordenes {
		if o == v {
			return o, nil
		}
	}
	return "", fmt.Errorf("unknown orden %q (valid: %s)", pedido, strings.Join(Ordenes, ", "))
}

// ordenar aplica el orden a la respuesta y lo anota en Meta.Orden. Con
// modelo, primero ordena por familias y después el modelo reordena los
// primeros de la página 1; si no puede, queda por familias y lo dice en
// Meta.AvisoOrden.
func (s *Service) ordenar(ctx context.Context, resp *searx.Response, orden, consulta string, pagina int) {
	if orden == "searxng" {
		resp.Meta.Orden = "searxng"
		return
	}
	resp.Results = porFamilias(resp.Results, s.Familias)
	resp.Meta.Orden = "familias"
	if orden != "modelo" || pagina > 1 || len(resp.Results) == 0 {
		return
	}
	rs, aviso := s.porModelo(ctx, consulta, resp.Results)
	if aviso != "" {
		resp.Meta.AvisoOrden = aviso
		return
	}
	resp.Results = rs
	resp.Meta.Orden = "modelo"
}

// Modelo es lo que el orden necesita de un modelo de lenguaje; *llm.Store lo
// cumple.
type Modelo interface {
	Available() bool
	Complete(ctx context.Context, prompt string) (string, error)
}

// maxOrdenModelo es cuántos resultados ve el modelo.
const maxOrdenModelo = 20

// porModelo le pide al modelo el orden de los primeros 20. Devuelve un slice
// nuevo (los que nombró el modelo, los que no nombró de esos 20 y el resto,
// con los puestos renumerados) o rs tal cual y un aviso de por qué no.
func (s *Service) porModelo(ctx context.Context, consulta string, rs []searx.Result) ([]searx.Result, string) {
	if s.Modelo == nil || !s.Modelo.Available() {
		return rs, "sin modelo configurado"
	}
	n := min(len(rs), maxOrdenModelo)
	if s.OrdenTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, s.OrdenTimeout)
		defer cancel()
	}
	txt, err := s.Modelo.Complete(ctx, promptOrden(consulta, rs[:n]))
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return rs, "el modelo tardó más de " + s.OrdenTimeout.String()
		}
		return rs, "el modelo falló"
	}
	elegidos := leerOrden(txt, n)
	if len(elegidos) == 0 {
		return rs, "respuesta del modelo ilegible"
	}
	out := make([]searx.Result, 0, len(rs))
	usado := make([]bool, n)
	for _, i := range elegidos {
		out = append(out, rs[i-1])
		usado[i-1] = true
	}
	for i := 0; i < n; i++ {
		if !usado[i] {
			out = append(out, rs[i])
		}
	}
	out = append(out, rs[n:]...)
	for i := range out {
		out[i].Rank = i + 1
	}
	return out, ""
}

// promptOrden arma el pedido: la búsqueda y los resultados numerados desde 1.
func promptOrden(consulta string, rs []searx.Result) string {
	var b strings.Builder
	b.WriteString("Ordená estos resultados de búsqueda del más útil al menos útil para la búsqueda.\n")
	b.WriteString("Respondé sólo con los números separados por comas, sin otro texto.\n\n")
	fmt.Fprintf(&b, "Búsqueda: %s\n\n", consulta)
	for i, r := range rs {
		fmt.Fprintf(&b, "%d. %s (%s)\n", i+1, r.Title, r.Domain)
		if sn := recortar(r.Snippet, 200); sn != "" {
			fmt.Fprintf(&b, "   %s\n", sn)
		}
	}
	return b.String()
}

// recortar deja como mucho n runas.
func recortar(s string, n int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

var numeros = regexp.MustCompile(`\d+`)

// leerOrden saca de la respuesta los números entre 1 y n, en el orden en que
// aparecen y sin repetir.
func leerOrden(respuesta string, n int) []int {
	var out []int
	visto := map[int]bool{}
	for _, m := range numeros.FindAllString(respuesta, -1) {
		i, err := strconv.Atoi(m)
		if err != nil || i < 1 || i > n || visto[i] {
			continue
		}
		visto[i] = true
		out = append(out, i)
	}
	return out
}

// tiempoOrden es el tiempo de fábrica para el modelo.
const tiempoOrden = 30 * time.Second
