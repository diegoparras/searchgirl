package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/diegoparras/searchgirl/internal/search"
	"github.com/diegoparras/searchgirl/internal/searx"
)

// fakeSearx stands in for the SearXNG container.
func fakeSearx(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			_, _ = w.Write([]byte(`{"query": "q", "results": [
				{"title": "T", "url": "https://example.org/", "content": "c", "engine": "ddg", "score": 1}
			], "answers": [], "corrections": [], "infoboxes": [], "suggestions": [], "unresponsive_engines": []}`))
		case "/autocompleter":
			_, _ = w.Write([]byte(`["q", ["qa", "qb"]]`))
		case "/healthz":
			_, _ = w.Write([]byte("OK"))
		default:
			http.NotFound(w, r)
		}
	}))
}

func newAPI(t *testing.T) (*httptest.Server, func()) {
	sx := fakeSearx(t)
	svc := &search.Service{Client: searx.New(sx.URL, time.Second), DefaultLanguage: "es"}
	mux := http.NewServeMux()
	New(svc, "9.9.9").Mount(mux)
	app := httptest.NewServer(mux)
	return app, func() { app.Close(); sx.Close() }
}

func TestSearchRequiresQ(t *testing.T) {
	app, done := newAPI(t)
	defer done()
	resp, err := http.Get(app.URL + "/api/search")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
	var e map[string]string
	_ = json.NewDecoder(resp.Body).Decode(&e)
	if e["error"] == "" {
		t.Fatal("error body missing")
	}
}

func TestSearchBadCategoryIs400(t *testing.T) {
	app, done := newAPI(t)
	defer done()
	resp, err := http.Get(app.URL + "/api/search?q=x&category=nope")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
}

func TestSearchOK(t *testing.T) {
	app, done := newAPI(t)
	defer done()
	resp, err := http.Get(app.URL + "/api/search?q=hola")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var out searx.Response
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if len(out.Results) != 1 || out.Results[0].Domain != "example.org" {
		t.Fatalf("results = %+v", out.Results)
	}
	if out.Language != "es" {
		t.Errorf("default language not applied: %q", out.Language)
	}
}

func TestConfigShape(t *testing.T) {
	app, done := newAPI(t)
	defer done()
	resp, err := http.Get(app.URL + "/api/config")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out["name"] != "Searchgirl" || out["version"] != "9.9.9" || out["tagline"] != "By SearXNG" {
		t.Fatalf("config = %v", out)
	}
	if out["auth_mode"] != "standalone" {
		t.Errorf("auth_mode default = %v", out["auth_mode"])
	}
	llm, _ := out["llm"].(map[string]any)
	if llm == nil || llm["available"] != false {
		t.Errorf("llm block = %v", out["llm"])
	}
}

// Con la fila del ritmo llena, la búsqueda da 503 con Retry-After, no un 502.
func TestSearchBusyIs503(t *testing.T) {
	sx := fakeSearx(t)
	defer sx.Close()
	svc := &search.Service{
		Client: searx.New(sx.URL, time.Second), DefaultLanguage: "es",
		Ritmo: &search.Ritmo{Intervalo: time.Hour, EsperaMax: time.Minute},
	}
	mux := http.NewServeMux()
	New(svc, "9.9.9").Mount(mux)
	app := httptest.NewServer(mux)
	defer app.Close()

	for i, want := range []int{http.StatusOK, http.StatusServiceUnavailable} {
		resp, err := http.Get(app.URL + "/api/search?q=x" + string(rune('a'+i)))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("búsqueda %d: status = %d, want %d", i+1, resp.StatusCode, want)
		}
		if want == http.StatusServiceUnavailable && resp.Header.Get("Retry-After") == "" {
			t.Error("falta Retry-After")
		}
	}
}

type memoriaContador struct{ n atomic.Int32 }

func (m *memoriaContador) Guardar(string, string, string, int, []searx.Result) { m.n.Add(1) }

// memoria=no en la API: la búsqueda no queda en la memoria (la marca no dice
// quién buscó).
func TestSearchMemoriaNo(t *testing.T) {
	sx := fakeSearx(t)
	defer sx.Close()
	m := &memoriaContador{}
	svc := &search.Service{Client: searx.New(sx.URL, time.Second), DefaultLanguage: "es", Memoria: m}
	mux := http.NewServeMux()
	New(svc, "9.9.9").Mount(mux)
	app := httptest.NewServer(mux)
	defer app.Close()

	for _, q := range []string{"/api/search?q=uno&memoria=no", "/api/search?q=dos"} {
		resp, err := http.Get(app.URL + q)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	if m.n.Load() != 1 {
		t.Fatalf("guardadas = %d, quiero 1 (sólo la que no dice memoria=no)", m.n.Load())
	}
}

// solo_motores=1 en la API llega a SearXNG como "sólo estos motores" (sin
// categoría); sin engines es un 400.
func TestSearchSoloMotores(t *testing.T) {
	var got url.Values
	sx := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Query()
		_, _ = w.Write([]byte(`{"query":"x","results":[]}`))
	}))
	defer sx.Close()
	svc := &search.Service{Client: searx.New(sx.URL, time.Second), DefaultLanguage: "es"}
	mux := http.NewServeMux()
	New(svc, "9.9.9").Mount(mux)
	app := httptest.NewServer(mux)
	defer app.Close()

	resp, err := http.Get(app.URL + "/api/search?q=x&engines=baidu&solo_motores=1")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || got.Get("engines") != "baidu" || got.Has("categories") {
		t.Fatalf("status %d, pedido a SearXNG %v", resp.StatusCode, got)
	}
	resp, err = http.Get(app.URL + "/api/search?q=x&solo_motores=1")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("sin engines: status %d, quiero 400", resp.StatusCode)
	}
}

func TestSearchOrdenDesconocido400(t *testing.T) {
	app, done := newAPI(t)
	defer done()
	resp, err := http.Get(app.URL + "/api/search?q=x&orden=azar")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, quiero 400", resp.StatusCode)
	}
}

func TestSearchMundoDesconocido400(t *testing.T) {
	app, done := newAPI(t)
	defer done()
	resp, err := http.Get(app.URL + "/api/search?q=x&mundo=xx")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, quiero 400", resp.StatusCode)
	}
}

func TestSearchSoloMundoSinMundo400(t *testing.T) {
	app, done := newAPI(t)
	defer done()
	resp, err := http.Get(app.URL + "/api/search?q=x&solo_mundo=1")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, quiero 400", resp.StatusCode)
	}
}

func TestConfigTraeIdiomasDelMundo(t *testing.T) {
	app, done := newAPI(t)
	defer done()
	resp, err := http.Get(app.URL + "/api/config")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		Mundo struct {
			Idiomas []string          `json:"idiomas"`
			Nombres map[string]string `json:"nombres"`
		} `json:"mundo"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.Mundo.Nombres["zh"] != "chino" || out.Mundo.Nombres["en"] != "inglés" || len(out.Mundo.Nombres) != 10 {
		t.Fatalf("nombres = %v", out.Mundo.Nombres)
	}
	if out.Mundo.Idiomas == nil {
		t.Fatalf("idiomas = nil; quiero una lista (aunque esté vacía)")
	}
}
