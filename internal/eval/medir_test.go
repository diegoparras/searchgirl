package eval

import (
	"math"
	"testing"

	"github.com/diegoparras/searchgirl/internal/searx"
)

func TestEsAceptable(t *testing.T) {
	dom := []string{"afip.gob.ar"}
	for _, u := range []string{"https://www.afip.gob.ar/x", "https://servicios.AFIP.gob.ar/y#z", "http://afip.gob.ar"} {
		if !EsAceptable(u, dom) {
			t.Errorf("%s debería ser aceptable para %v", u, dom)
		}
	}
	for _, u := range []string{"https://afip.gob.ar.estafa.com/", "https://noafip.gob.ar/", "no es una url"} {
		if EsAceptable(u, dom) {
			t.Errorf("%s NO debería ser aceptable para %v", u, dom)
		}
	}

	pref := []string{"mercadolibre.com.ar/jazmin"}
	if !EsAceptable("https://www.mercadolibre.com.ar/jazmin-chebar-cartera", pref) {
		t.Error("prefijo con ruta: debería aceptar")
	}
	if EsAceptable("https://www.mercadolibre.com.ar/otra", pref) {
		t.Error("prefijo con ruta: no debería aceptar otra ruta")
	}
	if !EsAceptable("https://WWW.MercadoLibre.com.ar/jazmin#arriba", pref) {
		t.Error("prefijo con ruta: mayúsculas en el dominio y fragmento no importan")
	}
}

func res(urls ...string) *searx.Response {
	r := &searx.Response{}
	for i, u := range urls {
		r.Results = append(r.Results, searx.Result{Rank: i + 1, URL: u, Engines: []string{"bing", "google cse"}})
	}
	return r
}

func TestMedirPuesto(t *testing.T) {
	c := Caso{ID: "afip", Aceptables: []string{"afip.gob.ar"}}
	r := res("https://a.com", "https://b.com", "https://www.afip.gob.ar/", "https://c.com", "https://d.com")
	r.Results[2].Engines = []string{"brave"}
	got := Medir(c, r)
	if got.Puesto != 3 || len(got.MotoresAcierto) != 1 || got.MotoresAcierto[0] != "brave" {
		t.Fatalf("Medir = %+v", got)
	}
	if got := Medir(c, res("https://a.com")); got.Puesto != 0 {
		t.Fatalf("sin aceptables: Puesto = %d, quiero 0", got.Puesto)
	}
}

func TestResumir(t *testing.T) {
	casos := []Caso{
		{ID: "uno", Aceptables: []string{"ok.com"}},
		{ID: "cuatro", Aceptables: []string{"ok.com"}},
		{ID: "nada", Aceptables: []string{"ok.com"}},
		{ID: "roto", Aceptables: []string{"ok.com"}},
	}
	r1 := res("https://ok.com/1")
	r1.Results[0].Engines = []string{"brave"} // único motor: aporte y único
	r4 := res("https://a.com", "https://b.com", "https://c.com", "https://ok.com/4")
	r4.Results[3].Engines = []string{"brave", "bing"} // aporte de los dos, sin único
	r4.Meta.EnginesFailed = []string{"duckduckgo"}
	rn := res("https://a.com")
	respuestas := map[string]*searx.Response{"uno": r1, "cuatro": r4, "nada": rn}
	rs := []ResultadoCaso{
		Medir(casos[0], r1),
		Medir(casos[1], r4),
		Medir(casos[2], rn),
		{ID: "roto", Error: "503"},
	}
	s := Resumir(rs, respuestas, casos)
	if s.Casos != 4 || s.Top3 != 1 || s.Top10 != 2 || s.Errores != 1 {
		t.Fatalf("Resumen = %+v", s)
	}
	if want := (1 + 0.25) / 4; math.Abs(s.MRR-want) > 1e-9 {
		t.Fatalf("MRR = %v, quiero %v", s.MRR, want)
	}
	if b := s.PorMotor["brave"]; b.Aportes != 2 || b.Unicos != 1 {
		t.Fatalf("brave = %+v", b)
	}
	if b := s.PorMotor["bing"]; b.Aportes != 1 || b.Unicos != 0 {
		t.Fatalf("bing = %+v", b)
	}
	if d := s.PorMotor["duckduckgo"]; d.Fallas != 1 {
		t.Fatalf("duckduckgo = %+v", d)
	}
}

// Respondio cuenta los casos en que el motor trajo al menos un resultado,
// acertado o no: un motor que responde vacío no aparece ni en aportes ni en
// fallas, y la prueba de motores necesita saber si respondió.
func TestResumirRespondio(t *testing.T) {
	casos := []Caso{{ID: "a", Aceptables: []string{"ok.com"}}, {ID: "b", Aceptables: []string{"ok.com"}}}
	rs := []ResultadoCaso{{ID: "a"}, {ID: "b"}}
	respuestas := map[string]*searx.Response{
		"a": {Results: []searx.Result{{URL: "https://x.com", Engines: []string{"baidu"}}, {URL: "https://y.com", Engines: []string{"baidu"}}}},
		"b": {Results: []searx.Result{}},
	}
	got := Resumir(rs, respuestas, casos).PorMotor["baidu"]
	if got.Respondio != 1 || got.Aportes != 0 {
		t.Fatalf("baidu = %+v, quiero respondio 1 y aportes 0", got)
	}
}

// Los tiempos se promedian sobre los casos sin error; los avisos de orden se
// cuentan.
func TestResumirTiempos(t *testing.T) {
	casos := []Caso{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	rs := []ResultadoCaso{{ID: "a", Ms: 100}, {ID: "b", Ms: 300}, {ID: "c", Error: "HTTP 500", Ms: 900}}
	respuestas := map[string]*searx.Response{
		"a": {Meta: searx.Meta{AvisoOrden: "respuesta del modelo ilegible"}},
		"b": {},
	}
	got := Resumir(rs, respuestas, casos)
	if got.MsPromedio != 200 || got.MsMax != 300 || got.ConAvisoOrden != 1 {
		t.Fatalf("promedio %d, máximo %d, con aviso %d; quiero 200, 300 y 1", got.MsPromedio, got.MsMax, got.ConAvisoOrden)
	}
}

// Sin esto, una corrida con SearXNG caído parece una mala medición.
func TestMedirAnotaAvisos(t *testing.T) {
	r := res("https://a.com")
	r.Meta.AvisoMundo = "chino: falló la búsqueda"
	r.Meta.EnginesFailed = []string{"yandex"}
	got := Medir(Caso{ID: "x", Aceptables: []string{"b.com"}}, r)
	if got.AvisoMundo != "chino: falló la búsqueda" || len(got.Fallaron) != 1 || got.Fallaron[0] != "yandex" || got.Devueltos != 1 {
		t.Fatalf("Medir = %+v", got)
	}
}
