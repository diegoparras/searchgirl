package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/diegoparras/searchgirl/internal/eval"
	"github.com/diegoparras/searchgirl/internal/searx"
)

// reporte es lo que queda escrito de cada corrida del banco. base_host es
// sólo el host: ni esquema, ni ruta, ni token.
type reporte struct {
	Fecha     string               `json:"fecha"`
	Etiqueta  string               `json:"etiqueta"`
	BaseHost  string               `json:"base_host"`
	Version   string               `json:"version"`
	Pausa     string               `json:"pausa"`
	Motores   []string             `json:"motores,omitempty"`
	Solo      bool                 `json:"solo,omitempty"`
	Tipos     []string             `json:"tipos,omitempty"`
	Orden     string               `json:"orden,omitempty"`
	Mundo     string               `json:"mundo,omitempty"`
	SoloMundo bool                 `json:"solo_mundo,omitempty"`
	Resumen   eval.Resumen         `json:"resumen"`
	Casos     []eval.ResultadoCaso `json:"casos"`
}

// dormir es la espera entre búsquedas; los tests la reemplazan.
var dormir = time.Sleep

// runEval corre el banco de prueba contra la API de una Searchgirl.
func runEval(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("eval", flag.ContinueOnError)
	fs.SetOutput(stderr)
	base := fs.String("base", "", "URL de la Searchgirl a medir (obligatorio)")
	tokenFile := fs.String("token-file", "", "archivo con el token de la API (obligatorio)")
	bancoPath := fs.String("banco", "eval/banco.json", "banco de búsquedas")
	etiqueta := fs.String("etiqueta", "medicion", "nombre de esta corrida, va en el archivo del reporte")
	salida := fs.String("salida", "eval/resultados", "carpeta donde se escribe el reporte")
	pausa := fs.Duration("pausa", 20*time.Second, "espera entre una búsqueda y la siguiente: una ráfaga hace que Google y Bing bloqueen la salida (0 = sin pausa)")
	motoresF := fs.String("motores", "", "motores a consultar, separados por coma (van como engines)")
	solo := fs.Bool("solo", false, "con -motores: consultar sólo esos motores, sin los de la categoría")
	tiposF := fs.String("tipos", "", "correr sólo los casos de estos tipos, separados por coma")
	mundo := fs.String("mundo", "", "buscar también en otros idiomas: códigos separados por coma (zh,en) o 1 para la lista de fábrica")
	soloMundo := fs.Bool("solo-mundo", false, "con -mundo: medir sólo lo de afuera, sin la búsqueda de siempre")
	orden := fs.String("orden", "", "orden que pide el banco: searxng, familias o modelo (vacío = el de fábrica de la Searchgirl)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	motores := lista(*motoresF)
	tipos := lista(*tiposF)
	bu, err := url.Parse(*base)
	if *base == "" || *tokenFile == "" || err != nil || bu.Host == "" || (*solo && len(motores) == 0) || (*soloMundo && *mundo == "") || !ordenValido(*orden) || !mundoValido.MatchString(*mundo) {
		fmt.Fprintln(stderr, "uso: searchgirl eval -base https://tu-searchgirl -token-file ARCHIVO [-banco eval/banco.json] [-etiqueta medicion] [-salida eval/resultados] [-pausa 20s] [-motores a,b [-solo]] [-tipos t1,t2] [-orden searxng|familias|modelo] [-mundo zh,en|1 [-solo-mundo]]")
		return 2
	}
	tok, err := os.ReadFile(*tokenFile)
	if err != nil {
		fmt.Fprintln(stderr, "searchgirl eval: no pude leer el archivo del token")
		return 1
	}
	token := strings.TrimSpace(string(tok))
	casos, err := eval.CargarBanco(*bancoPath)
	if err != nil {
		fmt.Fprintln(stderr, "searchgirl eval:", err)
		return 1
	}
	if len(tipos) > 0 {
		todos := map[string]bool{}
		var elegidos []eval.Caso
		for _, c := range casos {
			todos[c.Tipo] = true
			for _, t := range tipos {
				if c.Tipo == t {
					elegidos = append(elegidos, c)
				}
			}
		}
		if len(elegidos) == 0 {
			hay := make([]string, 0, len(todos))
			for t := range todos {
				hay = append(hay, t)
			}
			sort.Strings(hay)
			fmt.Fprintln(stderr, "searchgirl eval: ningún caso de esos tipos; hay:", strings.Join(hay, ", "))
			return 2
		}
		casos = elegidos
	}
	op := eval.Opciones{Motores: motores, Solo: *solo, Orden: *orden, Mundo: *mundo, SoloMundo: *soloMundo}

	hc := &http.Client{Timeout: 150 * time.Second} // el mundo puede tardar hasta 90 s
	ctx := context.Background()
	respuestas := map[string]*searx.Response{}
	var rs []eval.ResultadoCaso
	for i, c := range casos {
		if i > 0 && *pausa > 0 {
			dormir(*pausa)
		}
		inicio := time.Now()
		resp, err := eval.Buscar(ctx, hc, *base, token, c, op)
		ms := time.Since(inicio).Milliseconds()
		var r eval.ResultadoCaso
		if err != nil {
			r = eval.ResultadoCaso{ID: c.ID, Error: err.Error()}
		} else {
			respuestas[c.ID] = resp
			r = eval.Medir(c, resp)
		}
		r.Ms = ms
		rs = append(rs, r)
		switch {
		case r.Error != "":
			fmt.Fprintf(stdout, "%-28s error: %s\n", c.ID, r.Error)
		case r.Puesto == 0:
			fmt.Fprintf(stdout, "%-28s —\n", c.ID)
		default:
			fmt.Fprintf(stdout, "%-28s puesto %d (%s)\n", c.ID, r.Puesto, strings.Join(r.MotoresAcierto, ", "))
		}
	}

	res := eval.Resumir(rs, respuestas, casos)
	fmt.Fprintf(stdout, "\n%d casos · top 3: %d · top 10: %d · MRR: %.3f · errores: %d\n",
		res.Casos, res.Top3, res.Top10, res.MRR, res.Errores)
	fmt.Fprintf(stdout, "tiempo promedio %.1fs · máximo %.1fs\n", float64(res.MsPromedio)/1000, float64(res.MsMax)/1000)
	if res.ConAvisoOrden > 0 {
		fmt.Fprintf(stdout, "%d casos sin el orden pedido (ver aviso_orden)\n", res.ConAvisoOrden)
	}
	tabla := make([]string, 0, len(res.PorMotor))
	for m := range res.PorMotor {
		tabla = append(tabla, m)
	}
	sort.Slice(tabla, func(i, j int) bool {
		a, b := res.PorMotor[tabla[i]], res.PorMotor[tabla[j]]
		if a.Aportes != b.Aportes {
			return a.Aportes > b.Aportes
		}
		return tabla[i] < tabla[j]
	})
	fmt.Fprintf(stdout, "\n%-22s %9s %8s %7s %7s\n", "motor", "respondió", "aportes", "únicos", "fallas")
	for _, m := range tabla {
		p := res.PorMotor[m]
		fmt.Fprintf(stdout, "%-22s %9d %8d %7d %7d\n", m, p.Respondio, p.Aportes, p.Unicos, p.Fallas)
	}

	hoy := time.Now()
	rep := reporte{
		Fecha:     hoy.Format("2006-01-02"),
		Etiqueta:  *etiqueta,
		BaseHost:  bu.Host,
		Version:   version,
		Pausa:     pausa.String(),
		Motores:   motores,
		Solo:      *solo,
		Tipos:     tipos,
		Orden:     *orden,
		Mundo:     *mundo,
		SoloMundo: *soloMundo,
		Resumen:   res,
		Casos:     rs,
	}
	if err := os.MkdirAll(*salida, 0o755); err != nil {
		fmt.Fprintln(stderr, "searchgirl eval:", err)
		return 1
	}
	path := filepath.Join(*salida, rep.Fecha+"-"+*etiqueta+".json")
	b, _ := json.MarshalIndent(rep, "", "  ")
	if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
		fmt.Fprintln(stderr, "searchgirl eval:", err)
		return 1
	}
	fmt.Fprintln(stdout, "\nreporte:", path)
	return 0
}

// mundoValido acepta vacío, 1 o códigos de dos letras separados por coma.
// Que el código exista lo dice la API.
var mundoValido = regexp.MustCompile(`^(|1|[a-z]{2}(,[a-z]{2})*)$`)

// ordenValido acepta vacío (el de fábrica) o uno de los órdenes de la API.
func ordenValido(o string) bool {
	switch o {
	case "", "searxng", "familias", "modelo":
		return true
	}
	return false
}

// lista parte "a, b,,c" en [a b c].
func lista(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
