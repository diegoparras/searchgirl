package eval

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
)

func TestBuscarReintentaTras503(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer secreto" {
			t.Errorf("Authorization = %q", got)
		}
		if r.URL.Path != "/api/search" || r.URL.Query().Get("q") != "afip" || r.URL.Query().Get("category") != "general" {
			t.Errorf("pedido = %s", r.URL)
		}
		if n.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{"results":[{"url":"https://afip.gob.ar","engines":["bing"]}]}`))
	}))
	defer srv.Close()

	resp, err := Buscar(context.Background(), srv.Client(), srv.URL, "secreto", Caso{ID: "a", Consulta: "afip", Categoria: "general"}, Opciones{})
	if err != nil {
		t.Fatalf("Buscar: %v", err)
	}
	if n.Load() != 2 || len(resp.Results) != 1 || resp.Results[0].URL != "https://afip.gob.ar" {
		t.Fatalf("pedidos = %d, resp = %+v", n.Load(), resp)
	}
}

func TestBuscarNoReintentaDosVeces(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	if _, err := Buscar(context.Background(), srv.Client(), srv.URL, "t", Caso{ID: "a", Consulta: "x"}, Opciones{}); err == nil {
		t.Fatal("dos 503 seguidos: quería error")
	}
	if n.Load() != 2 {
		t.Fatalf("pedidos = %d, quiero 2", n.Load())
	}
}

// pedidoDelBanco devuelve la query que le llega a la API en un pedido del banco.
func pedidoDelBanco(t *testing.T, op Opciones) url.Values {
	t.Helper()
	var got url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Query()
		_, _ = w.Write([]byte(`{"results":[]}`))
	}))
	defer srv.Close()
	if _, err := Buscar(context.Background(), srv.Client(), srv.URL, "t", Caso{ID: "a", Consulta: "x"}, op); err != nil {
		t.Fatal(err)
	}
	return got
}

// Las búsquedas del banco son de prueba: nunca van a la memoria.
func TestBuscarMandaMemoriaNo(t *testing.T) {
	if got := pedidoDelBanco(t, Opciones{}); got.Get("memoria") != "no" {
		t.Fatalf("memoria = %q, quiero no", got.Get("memoria"))
	}
}

// Para probar un motor: engines con los motores pedidos y, con Solo, sólo
// ellos (solo_motores=1).
func TestBuscarMotoresSolo(t *testing.T) {
	got := pedidoDelBanco(t, Opciones{Motores: []string{"baidu", "sogou"}, Solo: true})
	if got.Get("engines") != "baidu,sogou" || got.Get("solo_motores") != "1" {
		t.Fatalf("pedido = %v", got)
	}
	got = pedidoDelBanco(t, Opciones{Motores: []string{"baidu"}})
	if got.Get("engines") != "baidu" || got.Has("solo_motores") {
		t.Fatalf("sin Solo: pedido = %v", got)
	}
}

// El banco puede pedir un orden; sin Orden no manda el parámetro.
func TestBuscarMandaOrden(t *testing.T) {
	if got := pedidoDelBanco(t, Opciones{Orden: "modelo"}); got.Get("orden") != "modelo" {
		t.Fatalf("orden = %q, quiero modelo", got.Get("orden"))
	}
	if got := pedidoDelBanco(t, Opciones{}); got.Has("orden") {
		t.Fatalf("sin Orden: pedido = %v", got)
	}
}

func TestBuscarMandaMundo(t *testing.T) {
	if got := pedidoDelBanco(t, Opciones{Mundo: "zh,en"}); got.Get("mundo") != "zh,en" {
		t.Fatalf("mundo = %q, quiero zh,en", got.Get("mundo"))
	}
	if got := pedidoDelBanco(t, Opciones{}); got.Has("mundo") {
		t.Fatalf("sin Mundo: pedido = %v", got)
	}
}

func TestBuscarMandaSoloMundo(t *testing.T) {
	if got := pedidoDelBanco(t, Opciones{Mundo: "zh", SoloMundo: true}); got.Get("mundo") != "zh" || got.Get("solo_mundo") != "1" {
		t.Fatalf("pedido = %v", got)
	}
	if got := pedidoDelBanco(t, Opciones{Mundo: "zh"}); got.Has("solo_mundo") {
		t.Fatalf("sin SoloMundo: pedido = %v", got)
	}
}
