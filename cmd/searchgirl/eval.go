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
	"sort"
	"strings"
	"time"

	"github.com/diegoparras/searchgirl/internal/eval"
	"github.com/diegoparras/searchgirl/internal/searx"
)

// reporte es lo que queda escrito de cada corrida del banco. base_host es
// sólo el host: ni esquema, ni ruta, ni token.
type reporte struct {
	Fecha    string               `json:"fecha"`
	Etiqueta string               `json:"etiqueta"`
	BaseHost string               `json:"base_host"`
	Version  string               `json:"version"`
	Pausa    string               `json:"pausa"`
	Resumen  eval.Resumen         `json:"resumen"`
	Casos    []eval.ResultadoCaso `json:"casos"`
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
	if err := fs.Parse(args); err != nil {
		return 2
	}
	bu, err := url.Parse(*base)
	if *base == "" || *tokenFile == "" || err != nil || bu.Host == "" {
		fmt.Fprintln(stderr, "uso: searchgirl eval -base https://tu-searchgirl -token-file ARCHIVO [-banco eval/banco.json] [-etiqueta medicion] [-salida eval/resultados] [-pausa 20s]")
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

	hc := &http.Client{Timeout: 90 * time.Second}
	ctx := context.Background()
	respuestas := map[string]*searx.Response{}
	var rs []eval.ResultadoCaso
	for i, c := range casos {
		if i > 0 && *pausa > 0 {
			dormir(*pausa)
		}
		resp, err := eval.Buscar(ctx, hc, *base, token, c)
		var r eval.ResultadoCaso
		if err != nil {
			r = eval.ResultadoCaso{ID: c.ID, Error: err.Error()}
		} else {
			respuestas[c.ID] = resp
			r = eval.Medir(c, resp)
		}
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
	motores := make([]string, 0, len(res.PorMotor))
	for m := range res.PorMotor {
		motores = append(motores, m)
	}
	sort.Slice(motores, func(i, j int) bool {
		a, b := res.PorMotor[motores[i]], res.PorMotor[motores[j]]
		if a.Aportes != b.Aportes {
			return a.Aportes > b.Aportes
		}
		return motores[i] < motores[j]
	})
	fmt.Fprintf(stdout, "\n%-22s %8s %7s %7s\n", "motor", "aportes", "únicos", "fallas")
	for _, m := range motores {
		p := res.PorMotor[m]
		fmt.Fprintf(stdout, "%-22s %8d %7d %7d\n", m, p.Aportes, p.Unicos, p.Fallas)
	}

	hoy := time.Now()
	rep := reporte{
		Fecha:    hoy.Format("2006-01-02"),
		Etiqueta: *etiqueta,
		BaseHost: bu.Host,
		Version:  version,
		Pausa:    pausa.String(),
		Resumen:  res,
		Casos:    rs,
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
