package search

import (
	"fmt"
	"sort"
	"strings"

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

// ordenar aplica el orden a la respuesta y lo anota en Meta.Orden.
func (s *Service) ordenar(resp *searx.Response, orden string) {
	switch orden {
	case "familias", "modelo":
		resp.Results = porFamilias(resp.Results, s.Familias)
		resp.Meta.Orden = "familias"
	default:
		resp.Meta.Orden = "searxng"
	}
}
