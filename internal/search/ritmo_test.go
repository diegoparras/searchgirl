package search

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/diegoparras/searchgirl/internal/cache"
	"github.com/diegoparras/searchgirl/internal/searx"
)

// Sin ritmo (nil o intervalo 0) no se espera nada.
func TestRitmoApagado(t *testing.T) {
	var nada *Ritmo
	for _, r := range []*Ritmo{nada, {}} {
		if d, err := r.Esperar(context.Background()); d != 0 || err != nil {
			t.Errorf("sin ritmo: espera=%v err=%v", d, err)
		}
	}
}

// Una ráfaga sale de a una por intervalo, en orden: la primera enseguida, la
// segunda un intervalo después, la tercera dos.
func TestRitmoEspaciaUnaRafaga(t *testing.T) {
	r := &Ritmo{Intervalo: 60 * time.Millisecond}
	inicio := time.Now()
	var mu sync.Mutex
	var salidas []time.Duration
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := r.Esperar(context.Background()); err != nil {
				t.Error(err)
			}
			mu.Lock()
			salidas = append(salidas, time.Since(inicio))
			mu.Unlock()
		}()
	}
	wg.Wait()
	if len(salidas) != 3 {
		t.Fatalf("salidas = %v", salidas)
	}
	ult := salidas[0]
	for _, s := range salidas {
		if s > ult {
			ult = s
		}
	}
	if ult < 115*time.Millisecond {
		t.Errorf("la tercera salió a %v; con 60ms de intervalo tenía que esperar al menos 120ms", ult)
	}
}

// Con la fila más larga que EsperaMax, el pedido no toma turno y avisa.
func TestRitmoEsperaMax(t *testing.T) {
	r := &Ritmo{Intervalo: time.Hour, EsperaMax: time.Minute}
	if _, err := r.Esperar(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Esperar(context.Background()); !errors.Is(err, ErrOcupado) {
		t.Fatalf("err = %v, want ErrOcupado", err)
	}
}

// Si el que espera se va, deja de esperar.
func TestRitmoCorteDelContexto(t *testing.T) {
	r := &Ritmo{Intervalo: time.Hour}
	_, _ = r.Esperar(context.Background())
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := r.Esperar(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
}

// En el servicio: las búsquedas que llegan a SearXNG respetan el ritmo y lo
// anotan en el log; las de la caché salen enseguida, sin turno.
func TestSearchRespetaElRitmo(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"query":"x","results":[{"url":"https://a.example/","title":"A","engines":["bing"]}]}`))
	}))
	defer ts.Close()
	var log strings.Builder
	s := &Service{
		Client:      searx.New(ts.URL, 5*time.Second),
		SearchCache: cache.New(time.Minute, 16),
		Ritmo:       &Ritmo{Intervalo: 80 * time.Millisecond},
		Log:         &log,
	}
	inicio := time.Now()
	for _, q := range []string{"uno", "dos", "uno"} { // la segunda "uno" sale de la caché
		if _, err := s.Search(context.Background(), Query{Query: q}); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(inicio); d < 75*time.Millisecond || d > 150*time.Millisecond {
		t.Errorf("tardó %v: dos búsquedas reales son un intervalo (80ms) y la de la caché no espera", d)
	}
	lineas := strings.Split(strings.TrimSpace(log.String()), "\n")
	if len(lineas) != 2 || strings.Contains(lineas[0], "espera=") || !strings.Contains(lineas[1], " espera=") {
		t.Errorf("log:\n%s", log.String())
	}
}
