package search

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/diegoparras/searchgirl/internal/searx"
)

// servicioConIdiomas arma un servicio contra un SearXNG falso cuyo catálogo
// tiene baidu, yandex, bing y duckduckgo en general, y devuelve los
// disabled_engines de cada pedido de búsqueda (sin contar /config).
func servicioConIdiomas(t *testing.T) (*Service, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var off []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/config" {
			_, _ = w.Write([]byte(`{"engines":[
				{"name":"baidu","categories":["general"],"enabled":true},
				{"name":"yandex","categories":["general"],"enabled":true},
				{"name":"bing","categories":["general"],"enabled":true},
				{"name":"duckduckgo","categories":["general"],"enabled":true}]}`))
			return
		}
		if r.URL.Query().Has("categories") {
			mu.Lock()
			off = append(off, r.URL.Query().Get("disabled_engines"))
			mu.Unlock()
		}
		_, _ = w.Write([]byte(`{"query":"x","results":[]}`))
	}))
	t.Cleanup(ts.Close)
	s := &Service{
		Client:          searx.New(ts.URL, 5*time.Second),
		DefaultLanguage: "es",
		LanguageEngines: map[string][]string{"zh": {"baidu"}, "ru": {"yandex"}},
	}
	return s, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), off...)
	}
}

func apagados(t *testing.T, s *Service, get func() []string, q Query) []string {
	t.Helper()
	if _, err := s.Search(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	got := get()
	if len(got) == 0 {
		t.Fatal("no llegó ningún pedido con categoría")
	}
	if got[len(got)-1] == "" {
		return nil
	}
	return strings.Split(got[len(got)-1], ",")
}

func TestMotoresDeOtroIdiomaSeApagan(t *testing.T) {
	s, get := servicioConIdiomas(t)
	got := apagados(t, s, get, Query{Query: "empanadas", Language: "es"})
	if want := []string{"baidu__general", "yandex__general"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("disabled_engines = %v, quiero %v", got, want)
	}
}

func TestMotoresDelIdiomaEntran(t *testing.T) {
	for _, lang := range []string{"zh-CN", "ZH", "zh"} {
		s, get := servicioConIdiomas(t)
		got := apagados(t, s, get, Query{Query: "鲁迅", Language: lang})
		if want := []string{"yandex__general"}; !reflect.DeepEqual(got, want) {
			t.Errorf("language=%s: disabled_engines = %v, quiero %v", lang, got, want)
		}
	}
}

func TestIdiomaAllApagaTodos(t *testing.T) {
	s, get := servicioConIdiomas(t)
	got := apagados(t, s, get, Query{Query: "x", Language: "all"})
	if want := []string{"baidu__general", "yandex__general"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("disabled_engines = %v, quiero %v", got, want)
	}
}

// Si un cliente pide un motor por engines, se respeta aunque sea de otro idioma.
func TestEnginesExplicitoNoSeFiltra(t *testing.T) {
	s, get := servicioConIdiomas(t)
	got := apagados(t, s, get, Query{Query: "x", Language: "es", Engines: []string{"baidu"}})
	if want := []string{"yandex__general"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("disabled_engines = %v, quiero %v", got, want)
	}
}

// El filtro por idioma y la separación de DuckDuckGo van juntos en el pedido
// principal, sin pisarse.
func TestIdiomaYSinIdiomaJuntos(t *testing.T) {
	s, get := servicioConIdiomas(t)
	s.NoLanguageEngines = []string{"duckduckgo"}
	got := apagados(t, s, get, Query{Query: "x", Language: "es"})
	if want := []string{"duckduckgo__general", "baidu__general", "yandex__general"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("disabled_engines = %v, quiero %v", got, want)
	}
}

func TestParseLanguageEngines(t *testing.T) {
	def := "zh:baidu,sogou,360search,quark;ru:yandex;ko:naver;cs:seznam"
	got := ParseLanguageEngines("", def)
	if len(got) != 4 || !reflect.DeepEqual(got["zh"], []string{"baidu", "sogou", "360search", "quark"}) || !reflect.DeepEqual(got["cs"], []string{"seznam"}) {
		t.Fatalf("default = %v", got)
	}
	if got := ParseLanguageEngines("-", def); len(got) != 0 {
		t.Fatalf("con - quiero vacío, dio %v", got)
	}
	got = ParseLanguageEngines(" ZH : baidu , sogou ; ; ru: ", def)
	if !reflect.DeepEqual(got, map[string][]string{"zh": {"baidu", "sogou"}}) {
		t.Fatalf("con espacios y mayúsculas = %v", got)
	}
}

// La variante "baidu warp" es el mismo motor chino: el filtro la cubre sin
// tener que nombrarla. Los nombres de la variable van en minúsculas.
func TestVarianteDeMotorDeIdiomaTambienSeApaga(t *testing.T) {
	var off string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/config" {
			_, _ = w.Write([]byte(`{"engines":[
				{"name":"baidu warp","categories":["general"],"enabled":true},
				{"name":"baiduzz","categories":["general"],"enabled":true},
				{"name":"bing","categories":["general"],"enabled":true}]}`))
			return
		}
		off = r.URL.Query().Get("disabled_engines")
		_, _ = w.Write([]byte(`{"query":"x","results":[]}`))
	}))
	defer ts.Close()
	s := &Service{Client: searx.New(ts.URL, 5*time.Second), DefaultLanguage: "es", LanguageEngines: ParseLanguageEngines("zh:BAIDU", "-")}
	if _, err := s.Search(context.Background(), Query{Query: "x", Language: "es"}); err != nil {
		t.Fatal(err)
	}
	if off != "baidu warp__general" {
		t.Fatalf("disabled_engines = %q, quiero baidu warp__general (y no baiduzz)", off)
	}
}
