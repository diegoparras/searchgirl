package search

import (
	"context"
	"errors"
	"sync"
	"time"
)

// ErrOcupado: la fila de búsquedas es tan larga que este pedido esperaría más
// que EsperaMax. Mejor avisarle al cliente que colgarlo.
var ErrOcupado = errors.New("hay demasiadas búsquedas en fila; probá de nuevo en un rato")

// Ritmo dosifica las búsquedas que salen a SearXNG: como mucho una cada
// Intervalo, en el orden en que llegan. Los motores (DuckDuckGo, Bing,
// Mojeek, Google) bloquean una dirección que les manda ráfagas; un cliente
// que larga cientos de búsquedas seguidas los dejaba bloqueados para todos.
// Las que salen de la caché no pasan por acá. nil o Intervalo 0 = sin ritmo.
type Ritmo struct {
	Intervalo time.Duration
	// EsperaMax es lo más que un pedido espera su turno; si la fila es más
	// larga, Esperar devuelve ErrOcupado sin tomar turno. 0 = sin tope.
	EsperaMax time.Duration

	mu      sync.Mutex
	proximo time.Time
}

// Esperar toma el próximo turno y espera hasta que llegue. Devuelve cuánto
// esperó. Si el contexto se corta mientras espera, devuelve su error (el
// turno queda usado: la fila no se reordena).
func (r *Ritmo) Esperar(ctx context.Context) (time.Duration, error) {
	if r == nil || r.Intervalo <= 0 {
		return 0, nil
	}
	r.mu.Lock()
	now := time.Now()
	turno := r.proximo
	if turno.Before(now) {
		turno = now
	}
	espera := turno.Sub(now)
	if r.EsperaMax > 0 && espera > r.EsperaMax {
		r.mu.Unlock()
		return 0, ErrOcupado
	}
	r.proximo = turno.Add(r.Intervalo)
	r.mu.Unlock()

	if espera <= 0 {
		return 0, nil
	}
	t := time.NewTimer(espera)
	defer t.Stop()
	select {
	case <-t.C:
		return espera, nil
	case <-ctx.Done():
		return espera, ctx.Err()
	}
}
