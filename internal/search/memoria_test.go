package search

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/diegoparras/searchgirl/internal/cache"
	"github.com/diegoparras/searchgirl/internal/searx"
)

type llamada struct {
	consulta, categoria, idioma string
	pagina                      int
	n                           int
}

type memoriaFalsa struct {
	mu       sync.Mutex
	llamadas []llamada
}

func (m *memoriaFalsa) Guardar(consulta, categoria, idioma string, pagina int, resultados []searx.Result) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.llamadas = append(m.llamadas, llamada{consulta, categoria, idioma, pagina, len(resultados)})
}

func (m *memoriaFalsa) total() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.llamadas)
}

func servicioConMemoria(t *testing.T, h http.HandlerFunc) (*Service, *memoriaFalsa) {
	t.Helper()
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	m := &memoriaFalsa{}
	return &Service{
		Client:          searx.New(ts.URL, 5*time.Second),
		DefaultLanguage: "es",
		SearchCache:     cache.New(time.Minute, 16),
		Memoria:         m,
	}, m
}

const dosResultados = `{"query":"x","results":[{"url":"https://a.com","title":"A","engines":["bing"]},{"url":"https://b.com","title":"B","engines":["brave"]}]}`

func TestMemoriaGuardaBusquedaReal(t *testing.T) {
	s, m := servicioConMemoria(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(dosResultados))
	})
	ctx := WithCaller(context.Background(), "custodia")
	if _, err := s.Search(ctx, Query{Query: "  Jazmín Chebar ", Page: 2}); err != nil {
		t.Fatal(err)
	}
	if m.total() != 1 {
		t.Fatalf("llamadas = %d, quiero 1", m.total())
	}
	got := m.llamadas[0]
	if got.consulta != "Jazmín Chebar" || got.categoria != "general" || got.idioma != "es" || got.pagina != 2 || got.n != 2 {
		t.Fatalf("Guardar(%+v)", got)
	}
}

func TestMemoriaNoGuardaCache(t *testing.T) {
	s, m := servicioConMemoria(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(dosResultados))
	})
	for range 2 {
		if _, err := s.Search(context.Background(), Query{Query: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	if m.total() != 1 {
		t.Fatalf("llamadas = %d, quiero 1 (la segunda sale de la caché)", m.total())
	}
}

func TestMemoriaNoGuardaFallas(t *testing.T) {
	s, m := servicioConMemoria(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	if _, err := s.Search(context.Background(), Query{Query: "x"}); err == nil {
		t.Fatal("quería error de SearXNG")
	}

	s2, m2 := servicioConMemoria(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(dosResultados))
	})
	s2.Ritmo = &Ritmo{Intervalo: time.Hour, EsperaMax: time.Minute}
	_, _ = s2.Search(context.Background(), Query{Query: "uno"})
	if _, err := s2.Search(context.Background(), Query{Query: "dos"}); err == nil {
		t.Fatal("quería ErrOcupado del ritmo")
	}
	if m.total() != 0 || m2.total() != 1 {
		t.Fatalf("llamadas: falla de SearXNG %d (quiero 0), ritmo %d (quiero 1: sólo la primera)", m.total(), m2.total())
	}
}

func TestMemoriaNoGuardaVacias(t *testing.T) {
	s, m := servicioConMemoria(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"query":"x","results":[]}`))
	})
	if _, err := s.Search(context.Background(), Query{Query: "x"}); err != nil {
		t.Fatal(err)
	}
	if m.total() != 0 {
		t.Fatalf("llamadas = %d, quiero 0", m.total())
	}
}

// Un cliente puede pedir que una búsqueda no quede en la memoria (por ejemplo,
// SecretarIA con algo personal). La marca no dice quién buscó.
func TestMemoriaRespetaNoGuardar(t *testing.T) {
	s, m := servicioConMemoria(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(dosResultados))
	})
	if _, err := s.Search(context.Background(), Query{Query: "algo íntimo", NoGuardar: true}); err != nil {
		t.Fatal(err)
	}
	if m.total() != 0 {
		t.Fatalf("llamadas = %d, quiero 0", m.total())
	}
}

// Los motores privados sólo los usa quien tiene su token: si su nombre quedara
// en la memoria, diría quién buscó. Se borran de cada resultado, los
// resultados que sólo trajo un motor privado no se guardan, y lo que queda es
// lo mismo que habría visto un cliente sin token.
func TestMemoriaNoGuardaMotoresPrivados(t *testing.T) {
	s, m := servicioConMemoria(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"query":"x","results":[
			{"url":"https://solo-brave.com","engines":["braveapi"]},
			{"url":"https://mixto.com","engines":["braveapi","bing"]},
			{"url":"https://publico.com","engines":["mojeek"]}]}`))
	})
	s.EngineTokens = map[string][]string{"secretaria": {"tok"}}
	s.PrivateEngines = []string{"braveapi"}
	var vistos []searx.Result
	s.Memoria = memoriaFunc(func(r []searx.Result) { vistos = r })
	if _, err := s.Search(WithCaller(context.Background(), "secretaria"), Query{Query: "x"}); err != nil {
		t.Fatal(err)
	}
	if len(vistos) != 2 || vistos[0].URL != "https://mixto.com" || vistos[1].URL != "https://publico.com" {
		t.Fatalf("guardados = %+v", vistos)
	}
	for _, r := range vistos {
		for _, e := range r.Engines {
			if e == "braveapi" {
				t.Fatalf("quedó un motor privado: %+v", r)
			}
		}
	}
	// La respuesta al cliente no cambia: sigue viendo lo de Brave.
	resp, _ := s.Search(WithCaller(context.Background(), "secretaria"), Query{Query: "x"})
	if len(resp.Results) != 3 || len(resp.Results[1].Engines) != 2 {
		t.Fatalf("la respuesta al cliente cambió: %+v", resp.Results)
	}
	_ = m
}

type memoriaFunc func([]searx.Result)

func (f memoriaFunc) Guardar(_, _, _ string, _ int, r []searx.Result) { f(r) }
