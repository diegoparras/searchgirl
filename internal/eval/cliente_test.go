package eval

import (
	"context"
	"net/http"
	"net/http/httptest"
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

	resp, err := Buscar(context.Background(), srv.Client(), srv.URL, "secreto", Caso{ID: "a", Consulta: "afip", Categoria: "general"})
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

	if _, err := Buscar(context.Background(), srv.Client(), srv.URL, "t", Caso{ID: "a", Consulta: "x"}); err == nil {
		t.Fatal("dos 503 seguidos: quería error")
	}
	if n.Load() != 2 {
		t.Fatalf("pedidos = %d, quiero 2", n.Load())
	}
}
