package search

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/diegoparras/searchgirl/internal/searx"
)

// Lo que trae sólo un motor flojo baja; si otro motor coincide, no pierde nada.
func TestBajarFlojos(t *testing.T) {
	rs := []searx.Result{
		{Rank: 1, URL: "coincide", Score: 2, Engines: []string{"mwmbl", "yahoo"}},
		{Rank: 2, URL: "flojo", Score: 1, Engines: []string{"Mwmbl"}},
		{Rank: 3, URL: "bueno", Score: 0.5, Engines: []string{"google cse"}},
		{Rank: 4, URL: "ultimo", Score: 0.1, Engines: []string{"yahoo"}},
	}
	antes := append([]searx.Result(nil), rs...)
	got := bajarFlojos(rs, []string{"mwmbl"})
	if want := []string{"coincide", "bueno", "flojo", "ultimo"}; !reflect.DeepEqual(urls(got), want) {
		t.Fatalf("orden = %v, quiero %v", urls(got), want)
	}
	if got[0].Score != 2 || got[2].Score != 0.2 {
		t.Fatalf("puntajes = %v y %v, quiero 2 y 0.2", got[0].Score, got[2].Score)
	}
	for i, r := range got {
		if r.Rank != i+1 {
			t.Fatalf("rank de %s = %d, quiero %d", r.URL, r.Rank, i+1)
		}
	}
	// La memoria recibe el mismo slice antes: no se toca.
	if !reflect.DeepEqual(rs, antes) {
		t.Fatalf("el original cambió: %+v", rs)
	}
}

func TestBajarFlojosSinMotoresNoCambia(t *testing.T) {
	rs := []searx.Result{{Rank: 1, URL: "a", Score: 1}, {Rank: 2, URL: "b", Score: 1, Engines: []string{"mwmbl"}}}
	if got := bajarFlojos(rs, nil); !reflect.DeepEqual(got, rs) {
		t.Fatalf("sin flojos = %+v", got)
	}
	if got := bajarFlojos(rs, []string{"mwmbl"}); got[0].Score != 1 {
		t.Fatalf("un resultado sin motores cambió: %+v", got[0])
	}
}

func TestBuscarBajaLosFlojosMenosConSoloMotores(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"query":"x","results":[
			{"url":"https://flojo.example/","title":"F","score":1,"engines":["mwmbl"]},
			{"url":"https://bueno.example/","title":"B","score":0.5,"engines":["google cse"]}]}`))
	}))
	defer ts.Close()
	s := servicioAB(ts.URL)
	s.MotoresFlojos = []string{"mwmbl"}
	for _, orden := range []string{"", "familias"} {
		resp, err := s.Search(context.Background(), Query{Query: "x", Orden: orden})
		if err != nil {
			t.Fatal(err)
		}
		if resp.Results[0].URL != "https://bueno.example/" {
			t.Fatalf("orden %q: primero %s", orden, resp.Results[0].URL)
		}
	}
	// Probar motores mide el motor tal cual.
	resp, err := s.Search(context.Background(), Query{Query: "x", Engines: []string{"mwmbl", "google cse"}, SoloMotores: true})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Results[0].URL != "https://flojo.example/" || resp.Results[0].Score != 1 {
		t.Fatalf("solo motores: primero %+v", resp.Results[0])
	}
}

func TestMotoresFlojosDeFabrica(t *testing.T) {
	for valor, want := range map[string][]string{"": {"mwmbl"}, "-": nil, "mojeek,mwmbl": {"mojeek", "mwmbl"}} {
		t.Setenv("SEARCHGIRL_MOTORES_FLOJOS", valor)
		if got := FromEnv().MotoresFlojos; !reflect.DeepEqual(got, want) {
			t.Fatalf("%q = %v, quiero %v", valor, got, want)
		}
	}
}

// Sin resultados, la API responde una lista vacía y no null.
func TestBajarFlojosVacioNoEsNil(t *testing.T) {
	for _, flojos := range [][]string{nil, {"mwmbl"}} {
		if got := bajarFlojos([]searx.Result{}, flojos); got == nil {
			t.Fatalf("con %v devolvió nil", flojos)
		}
	}
}
