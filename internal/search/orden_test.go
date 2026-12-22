package search

import (
	"context"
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
