// Package api is the JSON face of Searchgirl: thin handlers over
// internal/search. Every response is JSON; errors come back as
// {"error": "..."} with a matching status code.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/diegoparras/searchgirl/internal/answer"
	"github.com/diegoparras/searchgirl/internal/fetch"
	"github.com/diegoparras/searchgirl/internal/llm"
	"github.com/diegoparras/searchgirl/internal/novedades"
	"github.com/diegoparras/searchgirl/internal/search"
	"github.com/diegoparras/searchgirl/internal/tokens"
)

type Server struct {
	Search  *search.Service
	Reader  *fetch.Reader
	Answer  *answer.Engine
	Store   *llm.Store    // runtime-switchable LLM config (settings panel)
	Tokens  *tokens.Store // UI-issued Bearer tokens (Conexión MCP panel)
	Version string
	// Novedades por version (del CHANGELOG embebido): aviso en la UI tras
	// una actualizacion y historial del menu.
	Novedades []novedades.Version

	// AuthMode, LLM info and IsAdmin are injected by cmd/serve so this package
	// stays decoupled from auth and llm. Nil-safe defaults apply.
	AuthMode     func() string
	LLMAvailable func() bool
	LLMModel     func() string
	IsAdmin      func(*http.Request) bool // who may change the model from the UI
}

// isAdmin is the nil-safe gate: with no injected checker (e.g. tests), allow.
func (s *Server) isAdmin(r *http.Request) bool {
	return s.IsAdmin == nil || s.IsAdmin(r)
}

func New(svc *search.Service, version string) *Server {
	return &Server{Search: svc, Version: version}
}

func (s *Server) Mount(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/search", s.handleSearch)
	mux.HandleFunc("GET /api/suggest", s.handleSuggest)
	mux.HandleFunc("GET /api/engines", s.handleEngines)
	mux.HandleFunc("GET /api/categories", s.handleCategories)
	mux.HandleFunc("GET /api/config", s.handleConfig)
	mux.HandleFunc("GET /api/novedades", s.handleNovedades)
	mux.HandleFunc("POST /api/read", s.handleRead)
	mux.HandleFunc("POST /api/answer", s.handleAnswer)
	if s.Reader != nil {
		mux.HandleFunc("GET /thumb", s.Reader.ServeThumb)
	}
	if s.Store != nil {
		mux.HandleFunc("GET /api/settings", s.handleSettings)
		mux.HandleFunc("POST /api/settings", s.handleSettings)
		mux.HandleFunc("POST /api/settings/test", s.handleTestLLM)
		mux.HandleFunc("POST /api/settings/models", s.handleModels)
	}
	if s.Tokens != nil {
		mux.HandleFunc("GET /api/tokens", s.handleTokens)
		mux.HandleFunc("POST /api/tokens", s.handleTokens)
		mux.HandleFunc("DELETE /api/tokens", s.handleTokens)
	}
}

func (s *Server) handleAnswer(w http.ResponseWriter, r *http.Request) {
	if s.Answer == nil || !s.Answer.Available() {
		writeErr(w, http.StatusServiceUnavailable, "no hay un modelo configurado (ANTHROPIC_API_KEY o LLM_BASE_URL+LLM_MODEL)")
		return
	}
	var req answer.Request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Query) == "" {
		writeErr(w, http.StatusBadRequest, `body must be {"query": "..."}`)
		return
	}
	res, err := s.Answer.Answer(r.Context(), req)
	if err != nil {
		if isBadRequest(err) {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		upstreamErr(w, "answer", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleRead(w http.ResponseWriter, r *http.Request) {
	if s.Reader == nil {
		writeErr(w, http.StatusServiceUnavailable, "url reading is not enabled")
		return
	}
	var in struct {
		URL       string `json:"url"`
		MaxLength int    `json:"max_length"`
		Raw       bool   `json:"raw"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || strings.TrimSpace(in.URL) == "" {
		writeErr(w, http.StatusBadRequest, `body must be {"url": "https://..."}`)
		return
	}
	doc, err := s.Reader.Read(r.Context(), in.URL, in.MaxLength, in.Raw)
	if err != nil {
		// El motivo (esquema inválido, dirección no pública, host caído)
		// se loguea; al cliente le llega genérico para no revelar la lógica
		// SSRF ni segmentos de red interna.
		upstreamErr(w, "read", err)
		return
	}
	writeJSON(w, http.StatusOK, doc)
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	q := search.Query{
		Query:     qs.Get("q"),
		Category:  qs.Get("category"),
		Language:  qs.Get("language"),
		TimeRange: qs.Get("time_range"),
		// memoria=no: que esta búsqueda no quede en la memoria.
		NoGuardar: qs.Get("memoria") == "no",
	}
	if strings.TrimSpace(q.Query) == "" {
		writeErr(w, http.StatusBadRequest, "missing required parameter: q")
		return
	}
	if v := qs.Get("safesearch"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "safesearch must be 0, 1 or 2")
			return
		}
		q.SafeSearch = &n
	}
	if v := qs.Get("page"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			writeErr(w, http.StatusBadRequest, "page must be a positive integer")
			return
		}
		q.Page = n
	}
	if v := qs.Get("engines"); v != "" {
		for _, e := range strings.Split(v, ",") {
			if e = strings.TrimSpace(e); e != "" {
				q.Engines = append(q.Engines, e)
			}
		}
	}
	q.SoloMotores = qs.Get("solo_motores") == "1"
	// orden: searxng, familias o modelo (el modelo reordena los primeros 20).
	q.Orden = qs.Get("orden")
	q.Mundo = qs.Get("mundo")
	q.MundoOriginal = qs.Get("mundo_original") == "1"
	q.SoloMundo = qs.Get("solo_mundo") == "1"
	resp, err := s.Search.Search(r.Context(), q)
	if err != nil {
		if isBadRequest(err) {
			writeErr(w, http.StatusBadRequest, err.Error()) // culpa del input, sin internals
			return
		}
		upstreamErr(w, "search", err) // fallo de SearXNG: genérico al cliente, detalle al log
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleSuggest(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	suggestions, err := s.Search.Suggest(r.Context(), q)
	if err != nil {
		upstreamErr(w, "suggest", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"query": q, "suggestions": suggestions})
}

func (s *Server) handleEngines(w http.ResponseWriter, r *http.Request) {
	engines, err := s.Search.Engines(r.Context())
	if err != nil {
		upstreamErr(w, "engines", err)
		return
	}
	writeJSON(w, http.StatusOK, engines)
}

func (s *Server) handleCategories(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Search.Categories())
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	authMode := "standalone"
	if s.AuthMode != nil {
		authMode = s.AuthMode()
	}
	llmAvailable, llmModel := false, ""
	if s.LLMAvailable != nil {
		llmAvailable = s.LLMAvailable()
	}
	if llmAvailable && s.LLMModel != nil {
		llmModel = s.LLMModel()
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, map[string]any{
		"name":             "Searchgirl",
		"version":          s.Version,
		"tagline":          "By SearXNG",
		"role":             "Buscador de la suite",
		"auth_mode":        authMode,
		"default_language": s.Search.DefaultLanguage,
		"llm": map[string]any{
			"available":     llmAvailable,
			"model":         llmModel,
			"can_configure": s.Store != nil && s.isAdmin(r), // muestra el botón Ajustes solo a admin
		},
		"searxng_ok": s.Search.Healthy(ctx),
		"mundo":      mundoConfig(s.Search.MundoIdiomas),
	})
}

// mundoConfig: la lista de fábrica de mundo=1 y el nombre de cada idioma,
// para las casillas de la página.
func mundoConfig(fabrica []string) map[string]any {
	nombres := map[string]string{}
	for _, i := range search.IdiomasMundo {
		nombres[i.Codigo] = i.Nombre
	}
	idiomas := append([]string{}, fabrica...)
	return map[string]any{"idiomas": idiomas, "nombres": nombres}
}

var reSemver = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

// handleNovedades: GET /api/novedades?desde=X.Y.Z -> que cambio desde la
// ultima version vista en ese navegador hasta la que corre; ?todas=1 -> el
// historial hasta la actual. Detras del mismo gate que el resto de /api.
func (s *Server) handleNovedades(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	var vs []novedades.Version
	if qs.Get("todas") == "1" {
		vs = novedades.Hasta(s.Novedades, s.Version)
	} else {
		vista := qs.Get("desde")
		if !reSemver.MatchString(vista) {
			vista = ""
		}
		vs = novedades.Desde(s.Novedades, vista, s.Version)
	}
	writeJSON(w, http.StatusOK, map[string]any{"version": s.Version, "versiones": vs})
}

// isBadRequest tells validation errors (the caller's fault) apart from
// upstream failures. Validation errors come from internal/search before any
// network call.
func isBadRequest(err error) bool {
	msg := err.Error()
	for _, marker := range []string{"empty query", "solo_motores needs engines", "unknown category", "unknown time_range", "safesearch must be", "unknown orden", "unknown mundo language", "solo_mundo needs mundo"} {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// upstreamErr handles a backend/network failure: the detailed error goes to
// the server log (for the operator running `docker logs`), the client gets a
// generic 502 — no internal URLs, no SSRF logic, no SearXNG config hints.
// Si la fila del ritmo está llena es un 503 con Retry-After: el cliente puede
// volver a probar, no es una falla.
func upstreamErr(w http.ResponseWriter, op string, err error) {
	if errors.Is(err, search.ErrOcupado) {
		w.Header().Set("Retry-After", "30")
		writeErr(w, http.StatusServiceUnavailable, search.ErrOcupado.Error())
		return
	}
	fmt.Fprintf(os.Stderr, "searchgirl api: %s failed: %v\n", op, err)
	writeErr(w, http.StatusBadGateway, "el servicio de búsqueda no está disponible por el momento")
}
