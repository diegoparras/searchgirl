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

// Buscar corre un caso contra la API de una Searchgirl. Si la fila del ritmo
// está llena (503 con Retry-After), espera lo que pide y reintenta una vez.
func Buscar(ctx context.Context, hc *http.Client, base, token string, c Caso) (*searx.Response, error) {
	q := url.Values{"q": {c.Consulta}}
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
