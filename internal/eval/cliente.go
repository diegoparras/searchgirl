package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/diegoparras/searchgirl/internal/searx"
)

// esperaMax es lo más que el banco espera ante un 503 del ritmo.
const esperaMax = 120 * time.Second

// Opciones elige con qué motores corre el banco. Motores va como engines; con
// Solo, sólo esos motores (solo_motores=1), sin los de la categoría.
type Opciones struct {
	Motores []string
	Solo    bool
	// Orden, si no está vacío, va como orden (searxng, familias o modelo).
	Orden string
	// Mundo, si no está vacío, va como mundo (códigos de idioma o 1).
	Mundo string
	// SoloMundo pide sólo lo de afuera (solo_mundo=1): en la lista completa
	// va después de los primeros 10 y el top 10 no lo ve nunca.
	SoloMundo bool
}

// Buscar corre un caso contra la API de una Searchgirl. Si la fila del ritmo
// está llena (503 con Retry-After), espera lo que pide y reintenta una vez.
// Las búsquedas del banco son de prueba: siempre van con memoria=no.
func Buscar(ctx context.Context, hc *http.Client, base, token string, c Caso, op Opciones) (*searx.Response, error) {
	q := url.Values{"q": {c.Consulta}, "memoria": {"no"}}
	if len(op.Motores) > 0 {
		q.Set("engines", strings.Join(op.Motores, ","))
		if op.Solo {
			q.Set("solo_motores", "1")
		}
	}
	if op.Orden != "" {
		q.Set("orden", op.Orden)
	}
	if op.Mundo != "" {
		q.Set("mundo", op.Mundo)
		if op.SoloMundo {
			q.Set("solo_mundo", "1")
		}
	}
	if c.Categoria != "" {
		q.Set("category", c.Categoria)
	}
	if c.Idioma != "" {
		q.Set("language", c.Idioma)
	}
	u := strings.TrimRight(base, "/") + "/api/search?" + q.Encode()

	for intento := 0; ; intento++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := hc.Do(req)
		if err != nil {
			return nil, err
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		if resp.StatusCode == http.StatusServiceUnavailable && intento == 0 {
			espera := esperaMax
			if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s >= 0 {
				espera = min(time.Duration(s)*time.Second, esperaMax)
			}
			select {
			case <-time.After(espera):
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		var out searx.Response
		if err := json.Unmarshal(body, &out); err != nil {
			return nil, fmt.Errorf("respuesta inválida: %w", err)
		}
		return &out, nil
	}
}
