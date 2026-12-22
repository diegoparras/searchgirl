package search

import (
	"reflect"
	"testing"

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
