package search

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/diegoparras/searchgirl/internal/cache"
	"github.com/diegoparras/searchgirl/internal/searx"
)

func TestParseFamilias(t *testing.T) {
	fam := ParseFamilias("", DefaultFamilias)
	if fam["duckduckgo"] != "bing" || fam["braveapi"] != "brave" || fam["google"] != "google" {
		t.Fatalf("de fábrica = %v", fam)
	}
	if got := ParseFamilias("-", DefaultFamilias); len(got) != 0 {
		t.Fatalf(`"-" = %v, quiero vacío`, got)
	}
	if got := ParseFamilias("A:X, y ;b:", DefaultFamilias); !reflect.DeepEqual(got, map[string]string{"x": "a", "y": "a"}) {
		t.Fatalf("parse = %v", got)
	}
}

func TestFamiliaDeCubreVariantes(t *testing.T) {
	fam := ParseFamilias("", DefaultFamilias)
	for motor, quiero := range map[string]string{
		"google cse images": "google",
		"duckduckgo web":    "bing",
		"bing news":         "bing",
		"brave.news":        "brave",
		"braveapi":          "brave",
		"mojeek":            "mojeek",
		"googlex":           "googlex",
	} {
		if got := familiaDe(motor, fam); got != quiero {
			t.Errorf("familiaDe(%q) = %q, quiero %q", motor, got, quiero)
		}
	}
}

// Bing, DuckDuckGo y Yahoo son un solo índice: un voto. Google y Mojeek son
// dos.
func TestPorFamiliasUnaFamiliaCuentaUnaVez(t *testing.T) {
	fam := ParseFamilias("", DefaultFamilias)
	rs := []searx.Result{
		{Rank: 1, URL: "a", Score: 3, Engines: []string{"bing", "duckduckgo", "yahoo"}},
		{Rank: 2, URL: "b", Score: 2, Engines: []string{"google cse", "mojeek"}},
	}
	got := porFamilias(rs, fam)
	if got[0].URL != "b" || got[0].Score != 2 || got[0].Rank != 1 {
		t.Fatalf("primero = %+v, quiero b con score 2 y rank 1", got[0])
	}
	if got[1].URL != "a" || got[1].Score != 1 || got[1].Rank != 2 {
		t.Fatalf("segundo = %+v, quiero a con score 1 y rank 2", got[1])
	}
}

func TestPorFamiliasSinMotoresNoCambia(t *testing.T) {
	got := porFamilias([]searx.Result{{Rank: 1, URL: "a", Score: 5}}, ParseFamilias("", DefaultFamilias))
	if got[0].Score != 5 {
		t.Fatalf("score = %v, quiero 5", got[0].Score)
	}
}

// La memoria recibe el mismo slice antes de ordenar: ordenar no lo toca.
func TestPorFamiliasNoTocaElOriginal(t *testing.T) {
	rs := []searx.Result{
		{Rank: 1, URL: "a", Score: 3, Engines: []string{"bing", "duckduckgo", "yahoo"}},
		{Rank: 2, URL: "b", Score: 2, Engines: []string{"google cse", "mojeek"}},
	}
	antes := append([]searx.Result(nil), rs...)
	porFamilias(rs, ParseFamilias("", DefaultFamilias))
	if !reflect.DeepEqual(rs, antes) {
		t.Fatalf("el original cambió: %+v", rs)
	}
}

// sxAB responde A (de la familia Bing, score 3) antes que B (Google y Mojeek,
// score 2) y cuenta los pedidos.
func sxAB(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	n := &atomic.Int32{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		_, _ = w.Write([]byte(`{"query":"x","results":[
			{"url":"https://a.example/","title":"A","score":3,"engines":["bing","duckduckgo","yahoo"]},
			{"url":"https://b.example/","title":"B","score":2,"engines":["google cse","mojeek"]}]}`))
	}))
	return ts, n
}

func servicioAB(url string) *Service {
	return &Service{
		Client:          searx.New(url, time.Second),
		DefaultLanguage: "es",
		SearchCache:     cache.New(time.Minute, 16),
		Familias:        ParseFamilias("", DefaultFamilias),
	}
}

func TestOrdenFamiliasReordena(t *testing.T) {
	ts, _ := sxAB(t)
	defer ts.Close()
	s := servicioAB(ts.URL)
	resp, err := s.Search(context.Background(), Query{Query: "x", Orden: "familias"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Results[0].URL != "https://b.example/" || resp.Meta.Orden != "familias" {
		t.Fatalf("familias: primero %s, orden %q", resp.Results[0].URL, resp.Meta.Orden)
	}
	resp, err = s.Search(context.Background(), Query{Query: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Results[0].URL != "https://a.example/" || resp.Meta.Orden != "searxng" {
		t.Fatalf("de fábrica: primero %s, orden %q", resp.Results[0].URL, resp.Meta.Orden)
	}
}

func TestOrdenDesconocidoEsError(t *testing.T) {
	ts, _ := sxAB(t)
	defer ts.Close()
	_, err := servicioAB(ts.URL).Search(context.Background(), Query{Query: "x", Orden: "azar"})
	if err == nil || !strings.Contains(err.Error(), "unknown orden") {
		t.Fatalf("err = %v, quiero unknown orden", err)
	}
}

func TestOrdenVaEnLaClaveDeCache(t *testing.T) {
	ts, n := sxAB(t)
	defer ts.Close()
	s := servicioAB(ts.URL)
	for _, o := range []string{"searxng", "familias", "Familias"} {
		if _, err := s.Search(context.Background(), Query{Query: "x", Orden: o}); err != nil {
			t.Fatal(err)
		}
	}
	if n.Load() != 2 {
		t.Fatalf("pedidos a SearXNG = %d, quiero 2", n.Load())
	}
}

// La memoria guarda el puesto de SearXNG, no el reordenado.
func TestOrdenNoCambiaLoQueVaALaMemoria(t *testing.T) {
	ts, _ := sxAB(t)
	defer ts.Close()
	s := servicioAB(ts.URL)
	var guardado []searx.Result
	// Sin copiar: la memoria real guarda en segundo plano, así que si el orden
	// pisara este mismo slice, guardaría los puestos cambiados.
	s.Memoria = memoriaFunc(func(r []searx.Result) { guardado = r })
	if _, err := s.Search(context.Background(), Query{Query: "x", Orden: "familias"}); err != nil {
		t.Fatal(err)
	}
	if len(guardado) != 2 || guardado[0].URL != "https://a.example/" || guardado[0].Rank != 1 {
		t.Fatalf("memoria = %+v, quiero A con rank 1", guardado)
	}
}

// modeloFalso contesta lo que se le diga, cuenta llamadas y guarda el último
// pedido.
type modeloFalso struct {
	resp   string
	err    error
	demora time.Duration
	n      atomic.Int32
	prompt atomic.Value
}

func (m *modeloFalso) Available() bool { return true }

func (m *modeloFalso) Complete(ctx context.Context, prompt string) (string, error) {
	m.n.Add(1)
	m.prompt.Store(prompt)
	if m.demora > 0 {
		select {
		case <-time.After(m.demora):
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	return m.resp, m.err
}

// sxN responde n resultados de un mismo motor (titulados R1..Rn), en orden.
func sxN(t *testing.T, n int) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b strings.Builder
		b.WriteString(`{"query":"x","results":[`)
		for i := 1; i <= n; i++ {
			if i > 1 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, `{"url":"https://r%d.example/","title":"R%d","content":"c","score":%d,"engines":["mojeek"]}`, i, i, 100-i)
		}
		b.WriteString(`]}`)
		_, _ = w.Write([]byte(b.String()))
	}))
}

func titulos(rs []searx.Result) []string {
	var out []string
	for _, r := range rs {
		out = append(out, r.Title)
	}
	return out
}

func TestLeerOrden(t *testing.T) {
	for _, c := range []struct {
		resp string
		n    int
		want []int
	}{
		{"3, 1, 3, 9, 2", 3, []int{3, 1, 2}},
		{"1. foo\n2. bar", 2, []int{1, 2}},
		{"ninguno", 3, nil},
	} {
		if got := leerOrden(c.resp, c.n); !reflect.DeepEqual(got, c.want) {
			t.Errorf("leerOrden(%q, %d) = %v, quiero %v", c.resp, c.n, got, c.want)
		}
	}
}

func TestOrdenModeloReordena(t *testing.T) {
	ts := sxN(t, 3)
	defer ts.Close()
	s := servicioAB(ts.URL)
	s.Modelo = &modeloFalso{resp: "3,1"}
	resp, err := s.Search(context.Background(), Query{Query: "x", Orden: "modelo"})
	if err != nil {
		t.Fatal(err)
	}
	if got := titulos(resp.Results); !reflect.DeepEqual(got, []string{"R3", "R1", "R2"}) {
		t.Fatalf("orden = %v", got)
	}
	if resp.Results[0].Rank != 1 || resp.Results[2].Rank != 3 || resp.Meta.Orden != "modelo" || resp.Meta.AvisoOrden != "" {
		t.Fatalf("rank/meta = %d %d %+v", resp.Results[0].Rank, resp.Results[2].Rank, resp.Meta)
	}
}

func TestOrdenModeloSoloLosPrimeros20(t *testing.T) {
	ts := sxN(t, 25)
	defer ts.Close()
	s := servicioAB(ts.URL)
	m := &modeloFalso{resp: "20"}
	s.Modelo = m
	resp, err := s.Search(context.Background(), Query{Query: "x", Orden: "modelo"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Results[0].Title != "R20" || resp.Results[20].Title != "R21" || resp.Results[20].Rank != 21 {
		t.Fatalf("orden = %v", titulos(resp.Results))
	}
	if p := m.prompt.Load().(string); strings.Contains(p, "R21") {
		t.Fatalf("el pedido incluye el 21:\n%s", p)
	}
}

func TestOrdenModeloIlegibleCaeAFamilias(t *testing.T) {
	ts, _ := sxAB(t)
	defer ts.Close()
	s := servicioAB(ts.URL)
	m := &modeloFalso{resp: "no sé"}
	s.Modelo = m
	for i := 0; i < 2; i++ {
		resp, err := s.Search(context.Background(), Query{Query: "x", Orden: "modelo"})
		if err != nil {
			t.Fatal(err)
		}
		if resp.Results[0].URL != "https://b.example/" || resp.Meta.Orden != "familias" || resp.Meta.AvisoOrden != "respuesta del modelo ilegible" {
			t.Fatalf("primero %s, meta %+v", resp.Results[0].URL, resp.Meta)
		}
	}
	if m.n.Load() != 2 {
		t.Fatalf("llamadas al modelo = %d, quiero 2: lo fallido no queda en la caché", m.n.Load())
	}
}

func TestOrdenModeloLento(t *testing.T) {
	ts := sxN(t, 3)
	defer ts.Close()
	s := servicioAB(ts.URL)
	s.Modelo = &modeloFalso{resp: "3", demora: 200 * time.Millisecond}
	s.OrdenTimeout = 50 * time.Millisecond
	resp, err := s.Search(context.Background(), Query{Query: "x", Orden: "modelo"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(resp.Meta.AvisoOrden, "tardó") || resp.Results[0].Title != "R1" {
		t.Fatalf("meta %+v, primero %s", resp.Meta, resp.Results[0].Title)
	}
}

func TestOrdenModeloSinModelo(t *testing.T) {
	ts := sxN(t, 3)
	defer ts.Close()
	resp, err := servicioAB(ts.URL).Search(context.Background(), Query{Query: "x", Orden: "modelo"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Meta.AvisoOrden != "sin modelo configurado" || len(resp.Results) != 3 {
		t.Fatalf("meta %+v, %d resultados", resp.Meta, len(resp.Results))
	}
}

func TestOrdenModeloPagina2NoLlama(t *testing.T) {
	ts := sxN(t, 3)
	defer ts.Close()
	s := servicioAB(ts.URL)
	m := &modeloFalso{resp: "3"}
	s.Modelo = m
	resp, err := s.Search(context.Background(), Query{Query: "x", Orden: "modelo", Page: 2})
	if err != nil {
		t.Fatal(err)
	}
	if m.n.Load() != 0 || resp.Meta.Orden != "familias" || resp.Meta.AvisoOrden != "" {
		t.Fatalf("llamadas %d, meta %+v", m.n.Load(), resp.Meta)
	}
}
