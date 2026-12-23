// Package search is the orchestration layer: it applies Searchgirl's
// defaults and validation on top of the raw searx client. The API, the MCP
// tools and (later) the answer pipeline all go through here, so behavior is
// identical no matter which face made the request.
package search

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/diegoparras/searchgirl/internal/cache"
	"github.com/diegoparras/searchgirl/internal/searx"
)

type Service struct {
	Client          *searx.Client
	DefaultLanguage string
	DefaultSafe     int

	// Caches opcionales (nil = sin caché): búsquedas con TTL corto, catálogo
	// de engines con TTL largo.
	SearchCache  *cache.Cache
	EnginesCache *cache.Cache

	// EngineTokens habilita motores privados de SearXNG por cliente: nombre
	// del token Bearer (en minúsculas) -> tokens que se le pasan a SearXNG.
	// Quien no figura busca sin motores privados.
	EngineTokens map[string][]string

	// Memoria recibe cada búsqueda real exitosa con resultados (no las de la
	// caché, ni las fallidas, ni las marcadas NoGuardar), para guardarla sin
	// quién buscó: la interfaz no recibe el cliente. nil = sin memoria.
	Memoria Memoria

	// PrivateEngines son los motores con token (p. ej. braveapi): sólo los
	// consulta quien tiene el token, así que su nombre en la memoria diría
	// quién buscó. Nunca se guardan: se sacan de cada resultado y lo que sólo
	// trajeron ellos no va a la memoria. La respuesta al cliente no cambia.
	PrivateEngines []string

	// LanguageEngines son motores de un idioma (idioma base → motores): sólo
	// entran cuando la búsqueda está en ese idioma, o si se piden por engines.
	// Así un buscador chino no mete ruido en una búsqueda en castellano.
	LanguageEngines map[string][]string

	// Familias dice qué motores comparten índice (motor → familia), para que
	// con orden=familias cada índice cuente un solo voto.
	Familias map[string]string

	// Modelo reordena los primeros 20 con orden=modelo. nil = sin modelo:
	// esas búsquedas quedan por familias y lo avisan.
	Modelo Modelo
	// MotoresFlojos son los que traen mucho ruido: lo que trae sólo alguno de
	// ellos pesa menos (ver bajarFlojos). nil = ninguno.
	MotoresFlojos []string
	// OrdenTimeout es lo más que se espera al modelo (0 = sin límite).
	OrdenTimeout time.Duration

	// MundoIdiomas es la lista de fábrica de mundo=1.
	MundoIdiomas []string
	// MundoTimeout es lo más que espera todo el mundo de una búsqueda.
	MundoTimeout time.Duration
	// Traducciones guarda lo que ya tradujo el modelo. nil = sin caché.
	Traducciones *cache.Cache

	// OrdenDefault es el orden de las búsquedas que no piden uno (la página,
	// la Respuesta IA). Vacío = searxng.
	OrdenDefault string

	// Log recibe una línea por cada búsqueda que llega a SearXNG (no las que
	// salen de la caché): quién buscó, si fue con motores privados, qué
	// motores trajeron resultados y cuáles fallaron. Nunca la consulta en sí.
	// nil = sin log.
	Log io.Writer

	// NoLanguageEngines son motores que se consultan sin idioma, en un pedido
	// aparte a la vez que el principal, y se sacan del principal. DuckDuckGo
	// pide CAPTCHA cuando la búsqueda pide una región (es -> es-es) y responde
	// bien sin ella. Sólo aplica si el motor está en la categoría (o se pidió
	// por engines) y la búsqueda tiene idioma; nil = nunca.
	NoLanguageEngines []string

	// Ritmo dosifica las búsquedas que salen a SearXNG (ver ritmo.go). nil =
	// sin ritmo.
	Ritmo *Ritmo
}

// FromEnv builds the service the way the container runs it:
//
//	SEARXNG_URL                  base URL of the internal SearXNG (default http://searxng:8080)
//	SEARXNG_TIMEOUT              per-search timeout (default 10s)
//	SEARCHGIRL_DEFAULT_LANGUAGE  default language (default es)
//	SEARCHGIRL_SAFESEARCH        default safesearch 0|1|2 (default 0)
//	SEARCHGIRL_SEARXNG_TOKENS    motores privados por cliente: nombre:token,...
//	SEARCHGIRL_SIN_IDIOMA        motores que se consultan sin idioma (default duckduckgo; "-" = ninguno)
//	SEARCHGIRL_MOTORES_PRIVADOS  motores con token que nunca van a la memoria (default braveapi)
//	SEARCHGIRL_MOTORES_IDIOMA    motores que sólo entran con búsquedas en su idioma ("zh:baidu,sogou;ru:yandex"; "-" = ninguno)
//	SEARCHGIRL_FAMILIAS          motores que comparten índice ("bing:bing,duckduckgo,yahoo;..."; "-" = cada motor solo)
//	SEARCHGIRL_MOTORES_FLOJOS    motores ruidosos: lo que trae sólo alguno de ellos pesa menos (default mwmbl; "-" = ninguno)
//	SEARCHGIRL_MUNDO_IDIOMAS     idiomas de mundo=1 (default "en")
//	SEARCHGIRL_MUNDO_TIMEOUT     lo más que espera el mundo de una búsqueda (default 90s; 0 = sin límite)
//	SEARCHGIRL_ORDEN_TIMEOUT     lo más que se espera al modelo con orden=modelo (default 30s; 0 = sin límite)
//	SEARCHGIRL_RITMO             como mucho una búsqueda a SearXNG cada tanto (default 3s; 0 = sin ritmo)
//	SEARCHGIRL_RITMO_ESPERA_MAX  lo más que un pedido espera turno antes de rechazarse (default 60s)
func FromEnv() *Service {
	base := os.Getenv("SEARXNG_URL")
	if base == "" {
		base = "http://searxng:8080"
	}
	timeout := 10 * time.Second
	if t := os.Getenv("SEARXNG_TIMEOUT"); t != "" {
		if d, err := time.ParseDuration(t); err == nil && d > 0 {
			timeout = d
		}
	}
	lang := os.Getenv("SEARCHGIRL_DEFAULT_LANGUAGE")
	if lang == "" {
		lang = "es"
	}
	safe := 0
	if s := os.Getenv("SEARCHGIRL_SAFESEARCH"); s != "" {
		if n, err := strconv.Atoi(s); err == nil && n >= 0 && n <= 2 {
			safe = n
		}
	}
	cacheTTL := 5 * time.Minute
	if t := os.Getenv("SEARCHGIRL_CACHE_TTL"); t != "" {
		if d, err := time.ParseDuration(t); err == nil {
			cacheTTL = d // 0 desactiva
		}
	}
	cacheMax := 512
	if m := os.Getenv("SEARCHGIRL_CACHE_MAX"); m != "" {
		if n, err := strconv.Atoi(m); err == nil && n > 0 {
			cacheMax = n
		}
	}
	return &Service{
		Client:          searx.New(base, timeout),
		DefaultLanguage: lang,
		DefaultSafe:     safe,
		SearchCache:     cache.New(cacheTTL, cacheMax),
		EnginesCache:    cache.New(time.Hour, 4),
		EngineTokens:    ParseEngineTokens(os.Getenv("SEARCHGIRL_SEARXNG_TOKENS")),
		Log:             os.Stderr,

		NoLanguageEngines: ParseEngineList(os.Getenv("SEARCHGIRL_SIN_IDIOMA"), "duckduckgo"),
		PrivateEngines:    ParseEngineList(os.Getenv("SEARCHGIRL_MOTORES_PRIVADOS"), "braveapi"),
		LanguageEngines:   ParseLanguageEngines(os.Getenv("SEARCHGIRL_MOTORES_IDIOMA"), DefaultLanguageEngines),
		Familias:          ParseFamilias(os.Getenv("SEARCHGIRL_FAMILIAS"), DefaultFamilias),
		MotoresFlojos:     ParseEngineList(os.Getenv("SEARCHGIRL_MOTORES_FLOJOS"), "mwmbl"),
		OrdenTimeout:      envDuration("SEARCHGIRL_ORDEN_TIMEOUT", tiempoOrden),
		MundoIdiomas:      ParseEngineList(os.Getenv("SEARCHGIRL_MUNDO_IDIOMAS"), DefaultMundoIdiomas),
		MundoTimeout:      envDuration("SEARCHGIRL_MUNDO_TIMEOUT", tiempoMundo),
		Traducciones:      cache.New(24*time.Hour, 5000),
		Ritmo: &Ritmo{
			Intervalo: envDuration("SEARCHGIRL_RITMO", 3*time.Second),
			EsperaMax: envDuration("SEARCHGIRL_RITMO_ESPERA_MAX", time.Minute),
		},
	}
}

// envDuration lee una duración ("3s", "500ms"); "0" la apaga. Vacía o mal
// escrita da def.
func envDuration(name string, def time.Duration) time.Duration {
	v := strings.TrimSpace(os.Getenv(name))
	if v == "" {
		return def
	}
	if v == "0" {
		return 0
	}
	if d, err := time.ParseDuration(v); err == nil && d >= 0 {
		return d
	}
	return def
}

// ParseEngineList lee una lista de motores separados por comas. Vacía da def;
// "-" da ninguno.
// DefaultLanguageEngines son los motores de otro idioma que trae SearXNG.
const DefaultLanguageEngines = "zh:baidu,sogou,360search,quark;ru:yandex;ko:naver;cs:seznam"

// ParseLanguageEngines lee "zh:a,b;ru:c": idioma (en minúsculas) → motores.
// Vacío usa def; "-" es ninguno. Un idioma sin motores se ignora.
func ParseLanguageEngines(s, def string) map[string][]string {
	s = strings.TrimSpace(s)
	if s == "" {
		s = def
	}
	out := map[string][]string{}
	if s == "-" {
		return out
	}
	for _, grupo := range strings.Split(s, ";") {
		lang, motores, ok := strings.Cut(grupo, ":")
		lang = strings.ToLower(strings.TrimSpace(lang))
		if !ok || lang == "" {
			continue
		}
		if l := lowerAll(ParseEngineList(motores, "-")); len(l) > 0 {
			out[lang] = l
		}
	}
	return out
}

func ParseEngineList(s, def string) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		s = def
	}
	if s == "-" {
		return nil
	}
	var out []string
	for _, e := range strings.Split(s, ",") {
		if e = strings.TrimSpace(e); e != "" {
			out = append(out, e)
		}
	}
	return out
}

// Query is a search request before defaults. Zero values mean "use default".
// Memoria guarda lo que traen los buscadores. Guardar no puede bloquear.
type Memoria interface {
	Guardar(consulta, categoria, idioma string, pagina int, resultados []searx.Result)
}

type Query struct {
	Query      string
	Category   string
	Language   string
	TimeRange  string
	SafeSearch *int // nil = default
	Page       int
	Engines    []string
	// NoGuardar pide que esta búsqueda no quede en la memoria. No dice quién
	// buscó: es una marca de la búsqueda, no del cliente.
	NoGuardar bool
	// SoloMotores consulta sólo Engines, sin sumar los motores de la
	// categoría: sirve para probar un motor apagado sin tocar el resto.
	SoloMotores bool
	// Orden elige cómo se ordenan los resultados: searxng, familias o
	// modelo. Vacío = el de fábrica (Service.OrdenDefault).
	Orden string
	// Mundo pide buscar también en otros idiomas: códigos separados por
	// coma o "1" para la lista de fábrica (ver ParseMundo).
	Mundo string
	// MundoOriginal entrega los resultados de afuera sin traducir.
	MundoOriginal bool
	// SoloMundo devuelve sólo los resultados de afuera (lo usa la página).
	SoloMundo bool
	// sinPrivados no manda los tokens de los motores privados: las
	// búsquedas de afuera no gastan motores pagos.
	sinPrivados bool
}

func (s *Service) Search(ctx context.Context, q Query) (*searx.Response, error) {
	if strings.TrimSpace(q.Query) == "" {
		return nil, fmt.Errorf("empty query")
	}
	if q.Category == "" {
		q.Category = "general"
	}
	if !searx.ValidCategory(q.Category) {
		return nil, fmt.Errorf("unknown category %q (valid: %s)", q.Category, strings.Join(searx.Categories, ", "))
	}
	if !searx.ValidTimeRange(q.TimeRange) {
		return nil, fmt.Errorf("unknown time_range %q (valid: %s)", q.TimeRange, strings.Join(searx.TimeRanges, ", "))
	}
	if q.SoloMotores && len(q.Engines) == 0 {
		return nil, fmt.Errorf("solo_motores needs engines")
	}
	if q.Language == "" {
		q.Language = s.DefaultLanguage
	}
	orden, err := s.ordenDe(q.Orden)
	if err != nil {
		return nil, err
	}
	if q.SafeSearch != nil && (*q.SafeSearch < 0 || *q.SafeSearch > 2) {
		return nil, fmt.Errorf("safesearch must be 0, 1 or 2")
	}
	idiomas, err := ParseMundo(q.Mundo, s.MundoIdiomas)
	if err != nil {
		return nil, err
	}
	if q.SoloMundo && len(idiomas) == 0 {
		return nil, fmt.Errorf("solo_mundo needs mundo")
	}
	if q.Page < 1 {
		q.Page = 1
	}
	if len(idiomas) == 0 {
		return s.buscarBase(ctx, q, orden)
	}
	if q.Page > 1 {
		resp, err := s.buscarBase(ctx, q, orden)
		if err == nil {
			resp.Meta.AvisoMundo = "buscar en el mundo es sólo para la primera página"
		}
		return resp, err
	}
	inicio := time.Now()
	base := &searx.Response{Query: q.Query, Category: q.Category, Page: 1, Language: q.Language, Results: []searx.Result{}}
	if !q.SoloMundo {
		if base, err = s.buscarBase(ctx, q, orden); err != nil {
			return nil, err
		}
	}
	resp := s.buscarMundo(ctx, q, idiomas, base)
	resp.Meta.TookMs = time.Since(inicio).Milliseconds()
	return resp, nil
}

// buscarBase es la búsqueda de siempre, con q ya validada: caché, ritmo,
// memoria y orden.
func (s *Service) buscarBase(ctx context.Context, q Query, orden string) (*searx.Response, error) {
	safe := s.DefaultSafe
	if q.SafeSearch != nil {
		safe = *q.SafeSearch
	}
	tokens := s.EngineTokens[strings.ToLower(CallerFrom(ctx))]
	if q.sinPrivados {
		tokens = nil
	}
	params := searx.Params{
		Query:       strings.TrimSpace(q.Query),
		Category:    q.Category,
		Language:    q.Language,
		TimeRange:   q.TimeRange,
		SafeSearch:  safe,
		Page:        q.Page,
		Engines:     lowerAll(q.Engines),
		SoloMotores: q.SoloMotores,
		Tokens:      tokens,
	}
	// Los tokens van en la clave: un resultado con motores privados no se le
	// sirve desde la caché a quien no los tiene, ni al revés.
	key := fmt.Sprintf("%s|%s|%s|%s|%d|%d|%s|%s|%t|%s",
		strings.ToLower(params.Query), params.Category, params.Language,
		params.TimeRange, params.SafeSearch, params.Page, strings.Join(params.Engines, ","),
		strings.Join(params.Tokens, ","), params.SoloMotores, orden)
	caller := CallerFrom(ctx)
	val, cached, err := s.SearchCache.DoUnless(key, func() (any, error) {
		espera, err := s.Ritmo.Esperar(ctx)
		if err != nil {
			s.logSearch(caller, params, nil, espera, err)
			return nil, err
		}
		resp, err := s.searchSplit(ctx, params)
		s.logSearch(caller, params, resp, espera, err)
		if err == nil && s.Memoria != nil && !q.NoGuardar && resp != nil {
			if rs := sinPrivados(resp.Results, s.PrivateEngines); len(rs) > 0 {
				s.Memoria.Guardar(params.Query, params.Category, params.Language, params.Page, rs)
			}
		}
		if err == nil && resp != nil {
			if !params.SoloMotores && len(s.MotoresFlojos) > 0 {
				resp.Results = bajarFlojos(resp.Results, s.MotoresFlojos)
			}
			s.ordenar(ctx, resp, orden, params.Query, params.Page)
		}
		return resp, err
	}, noGuardarEnCache)
	if err != nil {
		return nil, err
	}
	// Clone: la caché comparte la instancia y los llamadores recortan slices.
	resp := val.(*searx.Response).Clone()
	resp.Meta.Cached = cached
	return resp, nil
}

// vacia dice si una respuesta no trajo nada (ni resultados, ni respuestas
// directas, ni infoboxes). No se guarda en la caché: casi siempre es que
// fallaron los motores, y repetir la búsqueda puede traer resultados.
func vacia(v any) bool {
	r, ok := v.(*searx.Response)
	return !ok || r == nil || (len(r.Results) == 0 && len(r.Answers) == 0 && len(r.Infoboxes) == 0)
}

// noGuardarEnCache: lo vacío y lo que no se pudo ordenar como se pidió (así
// la próxima vez se reintenta).
func noGuardarEnCache(v any) bool {
	if vacia(v) {
		return true
	}
	r, ok := v.(*searx.Response)
	return ok && r.Meta.AvisoOrden != ""
}

// searchSplit hace la búsqueda en SearXNG. Si algún motor de
// NoLanguageEngines entraría, lo saca del pedido principal y le pregunta
// aparte, sin idioma y sin categoría (con categoría, SearXNG sumaría todos
// los motores de ella), y junta los resultados. Si el pedido aparte falla, el
// motor cuenta como fallado y queda lo del principal.
func (s *Service) searchSplit(ctx context.Context, p searx.Params) (*searx.Response, error) {
	if p.SoloMotores {
		resp, err := s.Client.Search(ctx, p)
		if err != nil {
			return nil, err
		}
		return soloPedidos(resp, p.Engines), nil
	}
	sin := s.noLanguageFor(ctx, p)
	otros := s.otherLanguageFor(ctx, p)
	if len(sin) == 0 {
		if len(otros) > 0 {
			p.DisabledEngines = otros
		}
		return s.Client.Search(ctx, p)
	}
	main := p
	main.DisabledEngines = append(append([]string{}, sin...), otros...)
	main.Engines = without(p.Engines, sin)
	extra := searx.Params{
		Query: p.Query, Language: "all", TimeRange: p.TimeRange, SafeSearch: p.SafeSearch,
		Page: p.Page, Engines: sin, Tokens: p.Tokens,
	}

	type res struct {
		resp *searx.Response
		err  error
	}
	ch := make(chan res, 1)
	go func() {
		r, err := s.Client.Search(ctx, extra)
		ch <- res{r, err}
	}()
	resp, err := s.Client.Search(ctx, main)
	other := <-ch
	if err != nil {
		return nil, err
	}
	if other.err != nil {
		other.resp = &searx.Response{Meta: searx.Meta{EnginesFailed: sin}}
	}
	merged := searx.Merge(resp, other.resp)
	merged.Language = p.Language
	return merged, nil
}

// soloPedidos deja sólo lo que trajo algún motor pedido. Si SearXNG no tiene
// cargado ninguno (inactive, mal escrito), busca en silencio en toda General:
// eso se descarta, y los motores pedidos que no trajeron nada cuentan como
// fallados, para que una prueba de motores no dé por bueno a uno que no
// respondió.
func soloPedidos(resp *searx.Response, pedidos []string) *searx.Response {
	vistos := map[string]bool{}
	var quedan []searx.Result
	for _, r := range resp.Results {
		suyo := false
		for _, e := range r.Engines {
			if slices.Contains(pedidos, e) {
				vistos[e] = true
				suyo = true
			}
		}
		if suyo {
			quedan = append(quedan, r)
		}
	}
	if len(quedan) < len(resp.Results) {
		// Lo demás (respuestas, infoboxes) también vino de otros motores.
		resp.Answers, resp.Infoboxes, resp.Suggestions, resp.Corrections = nil, nil, nil, nil
		resp.Meta.Total = len(quedan)
	}
	for i := range quedan {
		quedan[i].Rank = i + 1
	}
	resp.Results = quedan
	for _, e := range pedidos {
		if !vistos[e] && !slices.Contains(resp.Meta.EnginesFailed, e) {
			resp.Meta.EnginesFailed = append(resp.Meta.EnginesFailed, e)
		}
	}
	return resp
}

func lowerAll(l []string) []string {
	if l == nil {
		return nil
	}
	out := make([]string, len(l))
	for i, e := range l {
		out[i] = strings.ToLower(strings.TrimSpace(e))
	}
	return out
}

// noLanguageFor devuelve los motores de NoLanguageEngines que esta búsqueda
// consultaría: los de la categoría según el catálogo de SearXNG o los pedidos
// por engines. Sin idioma (o "all") no hace falta separar nada; si el
// catálogo no responde, tampoco se separa.
func (s *Service) noLanguageFor(ctx context.Context, p searx.Params) []string {
	if len(s.NoLanguageEngines) == 0 || p.Language == "" || p.Language == "all" {
		return nil
	}
	cat, err := s.Engines(ctx)
	if err != nil {
		return nil
	}
	var out []string
	for _, name := range s.NoLanguageEngines {
		in := false
		for _, e := range cat[p.Category] {
			if e.Name == name {
				in = true
				break
			}
		}
		for _, e := range p.Engines {
			if e == name {
				in = true
			}
		}
		if in {
			out = append(out, name)
		}
	}
	return out
}

// otherLanguageFor devuelve los motores de LanguageEngines que esta búsqueda
// sumaría por su categoría pero son de otro idioma: se apagan en el pedido.
// El idioma base es lo anterior al primer "-", en minúsculas (zh-CN → zh);
// sin idioma o con "all", todos son de otro idioma. Los pedidos por engines
// se respetan. Un motor nombrado cubre también sus variantes ("baidu" apaga
// "baidu warp"). Si el catálogo no responde, no se apaga nada.
func (s *Service) otherLanguageFor(ctx context.Context, p searx.Params) []string {
	if len(s.LanguageEngines) == 0 {
		return nil
	}
	base, _, _ := strings.Cut(strings.ToLower(p.Language), "-")
	cat, err := s.Engines(ctx)
	if err != nil {
		return nil
	}
	apagar := map[string]bool{}
	for lang, motores := range s.LanguageEngines {
		if lang == base {
			continue
		}
		for _, m := range motores {
			for _, e := range cat[p.Category] {
				if (e.Name == m || strings.HasPrefix(e.Name, m+" ")) && !slices.Contains(p.Engines, e.Name) {
					apagar[e.Name] = true
				}
			}
		}
	}
	out := make([]string, 0, len(apagar))
	for name := range apagar {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func without(list, drop []string) []string {
	var out []string
	for _, e := range list {
		keep := true
		for _, d := range drop {
			if e == d {
				keep = false
				break
			}
		}
		if keep {
			out = append(out, e)
		}
	}
	return out
}

// logSearch escribe una línea por búsqueda real a SearXNG, por ejemplo:
//
//	searchgirl: busqueda cliente=secretaria privados=si categoria=general pagina=1 resultados=20 motores=braveapi:20,duckduckgo:7 fallaron=-
//
// motores cuenta en cuántos resultados aparece cada motor (un resultado
// puede venir de varios). Sirve para ver desde el log si un motor privado
// pago, como braveapi, se consultó y respondió. Si esperó turno por el ritmo,
// termina con espera=2.4s.
func (s *Service) logSearch(caller string, p searx.Params, resp *searx.Response, espera time.Duration, err error) {
	if s.Log == nil {
		return
	}
	if caller == "" {
		caller = "-"
	}
	privados := "no"
	if len(p.Tokens) > 0 {
		privados = "si"
	}
	head := fmt.Sprintf("searchgirl: busqueda cliente=%s privados=%s categoria=%s pagina=%d",
		caller, privados, p.Category, p.Page)
	tail := ""
	if espera > 0 {
		tail = fmt.Sprintf(" espera=%.1fs", espera.Seconds())
	}
	if err != nil {
		fmt.Fprintf(s.Log, "%s error=%q%s\n", head, err.Error(), tail)
		return
	}
	count := map[string]int{}
	for _, r := range resp.Results {
		for _, e := range r.Engines {
			count[e]++
		}
	}
	names := make([]string, 0, len(count))
	for e := range count {
		names = append(names, e)
	}
	sort.Strings(names)
	motores := make([]string, 0, len(names))
	for _, e := range names {
		motores = append(motores, fmt.Sprintf("%s:%d", e, count[e]))
	}
	fallaron := strings.Join(resp.Meta.EnginesFailed, ",")
	if fallaron == "" {
		fallaron = "-"
	}
	m := strings.Join(motores, ",")
	if m == "" {
		m = "-"
	}
	fmt.Fprintf(s.Log, "%s resultados=%d motores=%s fallaron=%s%s\n", head, len(resp.Results), m, fallaron, tail)
}

func (s *Service) Suggest(ctx context.Context, q string) ([]string, error) {
	return s.Client.Suggest(ctx, q)
}

func (s *Service) Engines(ctx context.Context) (map[string][]searx.EngineInfo, error) {
	val, _, err := s.EnginesCache.Do("engines", func() (any, error) {
		return s.Client.Engines(ctx)
	})
	if err != nil {
		return nil, err
	}
	return val.(map[string][]searx.EngineInfo), nil
}

func (s *Service) Categories() []string { return searx.Categories }

func (s *Service) Healthy(ctx context.Context) bool { return s.Client.Healthy(ctx) }

// sinPrivados devuelve copias de los resultados sin los motores privados, y
// sin los resultados que sólo trajo un motor privado. No toca la respuesta
// original (la comparte la caché).
func sinPrivados(rs []searx.Result, privados []string) []searx.Result {
	out := make([]searx.Result, 0, len(rs))
	for _, r := range rs {
		var motores []string
		for _, e := range r.Engines {
			if !slices.Contains(privados, e) {
				motores = append(motores, e)
			}
		}
		if len(r.Engines) > 0 && len(motores) == 0 {
			continue
		}
		r.Engines = motores
		out = append(out, r)
	}
	return out
}
