package search

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/diegoparras/searchgirl/internal/cache"
	"github.com/diegoparras/searchgirl/internal/searx"
)

// sxMundo contesta según el idioma pedido y anota cada pedido (idioma,
// consulta y tokens).
type sxMundo struct {
	*httptest.Server
	mu       sync.Mutex
	pedidos  []url3
	alPedido func(lang string) // opcional: se llama al recibir cada pedido
}

type url3 struct{ lang, q, tokens string }

func (s *sxMundo) vistos() []url3 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]url3(nil), s.pedidos...)
}

func nuevoSxMundo(t *testing.T) *sxMundo {
	t.Helper()
	s := &sxMundo{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lang := r.FormValue("language")
		s.mu.Lock()
		s.pedidos = append(s.pedidos, url3{lang, r.FormValue("q"), r.FormValue("tokens")})
		s.mu.Unlock()
		if s.alPedido != nil {
			s.alPedido(lang)
		}
		switch lang {
		case "zh-CN":
			_, _ = w.Write([]byte(`{"query":"x","results":[
				{"url":"https://zh.example/","title":"铆钉包","content":"手工","score":3,"engines":["360search"]},
				{"url":"https://dup.example/","title":"重复","score":2,"engines":["bing"]}]}`))
		case "en":
			_, _ = w.Write([]byte(`{"query":"x","results":[
				{"url":"https://en.example/","title":"studded bag","content":"handmade","score":4,"engines":["bing"]}]}`))
		default:
			_, _ = w.Write([]byte(`{"query":"x","results":[
				{"url":"https://base.example/","title":"Base","score":5,"engines":["google"]},
				{"url":"https://dup.example/","title":"Repetida","score":1,"engines":["google"]}]}`))
		}
	}))
	t.Cleanup(s.Close)
	return s
}

// modeloMundo traduce la búsqueda con lo que diga busqueda y contesta los
// pedidos de títulos con "N. Traducido N". Anota cuántos títulos trajo el
// pedido más largo; si el pedido dice fallaSi, falla.
type modeloMundo struct {
	busqueda   string
	fallaSi    string
	nBusqueda  atomic.Int32
	nResult    atomic.Int32
	maxTitulos atomic.Int32
}

func (m *modeloMundo) Available() bool { return true }

func (m *modeloMundo) Complete(_ context.Context, prompt string) (string, error) {
	if strings.Contains(prompt, "Traducí esta búsqueda") {
		m.nBusqueda.Add(1)
		return m.busqueda, nil
	}
	m.nResult.Add(1)
	n := int32(0)
	for _, l := range strings.Split(prompt, "\n") {
		if numeroDeLinea.MatchString(l) {
			n++
		}
	}
	for {
		v := m.maxTitulos.Load()
		if n <= v || m.maxTitulos.CompareAndSwap(v, n) {
			break
		}
	}
	if m.fallaSi != "" && strings.Contains(prompt, m.fallaSi) {
		return "", errors.New("el modelo no contestó")
	}
	var b strings.Builder
	for i := 1; i <= 20; i++ {
		b.WriteString(strings.ReplaceAll("N. Traducido N\n", "N", strconv.Itoa(i)))
	}
	return b.String(), nil
}

// sxMuchos contesta n resultados en chino ("título 1".."título n") y nada
// en los demás idiomas.
func sxMuchos(t *testing.T, n int) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var rs []string
		if r.FormValue("language") == "zh-CN" {
			for i := 1; i <= n; i++ {
				rs = append(rs, fmt.Sprintf(`{"url":"https://zh.example/%d","title":"título %d","content":"resumen %d","score":%d,"engines":["baidu"]}`, i, i, i, 100-i))
			}
		}
		_, _ = w.Write([]byte(`{"query":"x","results":[` + strings.Join(rs, ",") + `]}`))
	}))
	t.Cleanup(s.Close)
	return s
}

func TestMundoTraduceTitulosDeA10(t *testing.T) {
	m := &modeloMundo{busqueda: "zh: 铆钉包"}
	s := servicioMundo(sxMuchos(t, 25).URL, m)
	resp, err := s.Search(context.Background(), Query{Query: "cartera", Mundo: "zh", SoloMundo: true})
	if err != nil {
		t.Fatal(err)
	}
	if m.nResult.Load() != 2 || m.maxTitulos.Load() != 10 {
		t.Fatalf("pedidos de títulos %d, el más largo con %d; quiero 2 de 10", m.nResult.Load(), m.maxTitulos.Load())
	}
	if resp.Meta.AvisoMundo != "" || len(resp.Results) != 20 {
		t.Fatalf("aviso %q, %d resultados", resp.Meta.AvisoMundo, len(resp.Results))
	}
	for _, r := range resp.Results {
		if !strings.HasPrefix(r.Title, "Traducido ") || !strings.HasPrefix(r.TituloOriginal, "título ") {
			t.Fatalf("título sin traducir: %+v", r)
		}
		// El resumen queda en su idioma: no hay original aparte.
		if !strings.HasPrefix(r.Snippet, "resumen ") {
			t.Fatalf("el resumen no tiene que cambiar: %+v", r)
		}
	}
}

func TestMundoUnaTandaFallaLaOtraSigue(t *testing.T) {
	m := &modeloMundo{busqueda: "zh: 铆钉包", fallaSi: "título 11"}
	s := servicioMundo(sxMuchos(t, 20).URL, m)
	resp, err := s.Search(context.Background(), Query{Query: "cartera", Mundo: "zh", SoloMundo: true})
	if err != nil {
		t.Fatal(err)
	}
	u := porURL(resp.Results)
	if r := u["https://zh.example/1"]; r.Title != "Traducido 1" {
		t.Fatalf("la primera tanda tenía que traducirse: %+v", r)
	}
	if r := u["https://zh.example/11"]; r.Title != "título 11" || r.TituloOriginal != "" {
		t.Fatalf("la segunda tanda tenía que quedar en su idioma: %+v", r)
	}
	if resp.Meta.AvisoMundo != "chino: algunos títulos quedaron sin traducir" {
		t.Fatalf("aviso = %q", resp.Meta.AvisoMundo)
	}
}

func TestMundoTodasLasTandasFallan(t *testing.T) {
	m := &modeloMundo{busqueda: "zh: 铆钉包", fallaSi: "título"}
	s := servicioMundo(sxMuchos(t, 20).URL, m)
	resp, err := s.Search(context.Background(), Query{Query: "cartera", Mundo: "zh", SoloMundo: true})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Meta.AvisoMundo != "chino: no se pudieron traducir los resultados" || len(resp.Results) != 20 {
		t.Fatalf("aviso %q, %d resultados", resp.Meta.AvisoMundo, len(resp.Results))
	}
}

func servicioMundo(url string, m Modelo) *Service {
	return &Service{
		Client:          searx.New(url, time.Second),
		DefaultLanguage: "es",
		SearchCache:     cache.New(time.Minute, 64),
		Traducciones:    cache.New(time.Minute, 64),
		MundoIdiomas:    []string{"en", "zh"},
		MundoTimeout:    5 * time.Second,
		Modelo:          m,
	}
}

func porURL(rs []searx.Result) map[string]searx.Result {
	out := map[string]searx.Result{}
	for _, r := range rs {
		out[r.URL] = r
	}
	return out
}

func TestMundoMezclaYMarca(t *testing.T) {
	sx := nuevoSxMundo(t)
	s := servicioMundo(sx.URL, &modeloMundo{busqueda: "zh: 铆钉包\nen: studded bag"})
	resp, err := s.Search(context.Background(), Query{Query: "cartera con tachas", Mundo: "zh,en"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(resp.Meta.Mundo, []string{"zh", "en"}) || resp.Meta.AvisoMundo != "" {
		t.Fatalf("meta = %+v", resp.Meta)
	}
	u := porURL(resp.Results)
	zh, en := u["https://zh.example/"], u["https://en.example/"]
	if zh.Idioma != "zh" || zh.Title != "Traducido 1" || zh.TituloOriginal != "铆钉包" || zh.Snippet != "手工" {
		t.Fatalf("zh = %+v", zh)
	}
	if en.Idioma != "en" || en.TituloOriginal != "studded bag" {
		t.Fatalf("en = %+v", en)
	}
	if d := u["https://dup.example/"]; d.Idioma != "" || len(resp.Results) != 4 {
		t.Fatalf("la repetida tiene que quedar una sola vez y de la base: %+v (%d resultados)", d, len(resp.Results))
	}
	// La base no llega a 10: primero entera, después los de afuera por puntaje.
	var orden []string
	for i, r := range resp.Results {
		orden = append(orden, r.URL)
		if r.Rank != i+1 {
			t.Fatalf("rank %d en el puesto %d", r.Rank, i+1)
		}
	}
	want := []string{"https://base.example/", "https://dup.example/", "https://en.example/", "https://zh.example/"}
	if !reflect.DeepEqual(orden, want) {
		t.Fatalf("orden = %v", orden)
	}
}

func TestMundoOriginalNoTraduceResultados(t *testing.T) {
	sx := nuevoSxMundo(t)
	m := &modeloMundo{busqueda: "zh: 铆钉包"}
	s := servicioMundo(sx.URL, m)
	resp, err := s.Search(context.Background(), Query{Query: "cartera", Mundo: "zh", MundoOriginal: true})
	if err != nil {
		t.Fatal(err)
	}
	zh := porURL(resp.Results)["https://zh.example/"]
	if m.nResult.Load() != 0 || zh.Title != "铆钉包" || zh.TituloOriginal != "" || zh.Idioma != "zh" {
		t.Fatalf("pedidos de resultados %d, zh = %+v", m.nResult.Load(), zh)
	}
}

func TestSoloMundoSinBase(t *testing.T) {
	sx := nuevoSxMundo(t)
	s := servicioMundo(sx.URL, &modeloMundo{busqueda: "zh: 铆钉包"})
	resp, err := s.Search(context.Background(), Query{Query: "cartera", Mundo: "zh", SoloMundo: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range sx.vistos() {
		if p.lang == "es" {
			t.Fatalf("con solo_mundo no se busca la base: %+v", sx.vistos())
		}
	}
	for _, r := range resp.Results {
		if r.Idioma == "" {
			t.Fatalf("resultado sin idioma: %+v", r)
		}
	}
	if len(resp.Results) != 2 {
		t.Fatalf("resultados = %d, quiero los 2 de zh", len(resp.Results))
	}
}

func TestSoloMundoSinMundoEsError(t *testing.T) {
	sx := nuevoSxMundo(t)
	_, err := servicioMundo(sx.URL, nil).Search(context.Background(), Query{Query: "x", SoloMundo: true})
	if err == nil || !strings.Contains(err.Error(), "solo_mundo needs mundo") {
		t.Fatalf("err = %v", err)
	}
}

func TestMundoIdiomaDesconocidoEsError(t *testing.T) {
	sx := nuevoSxMundo(t)
	_, err := servicioMundo(sx.URL, nil).Search(context.Background(), Query{Query: "x", Mundo: "xx"})
	if err == nil || !strings.Contains(err.Error(), "unknown mundo language") {
		t.Fatalf("err = %v", err)
	}
}

func TestMundoSinModelo(t *testing.T) {
	sx := nuevoSxMundo(t)
	resp, err := servicioMundo(sx.URL, nil).Search(context.Background(), Query{Query: "cartera", Mundo: "zh"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Meta.AvisoMundo != "sin modelo configurado" || len(resp.Results) != 2 || len(sx.vistos()) != 1 {
		t.Fatalf("meta %+v, %d resultados, %d pedidos", resp.Meta, len(resp.Results), len(sx.vistos()))
	}
}

func TestMundoSalteaElIdiomaDeLaBusqueda(t *testing.T) {
	sx := nuevoSxMundo(t)
	s := servicioMundo(sx.URL, &modeloMundo{busqueda: "zh: 铆钉包\nen: bag"})
	resp, err := s.Search(context.Background(), Query{Query: "bag", Language: "en", Mundo: "en,zh"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(resp.Meta.Mundo, []string{"zh"}) || len(sx.vistos()) != 2 {
		t.Fatalf("mundo %v, pedidos %+v", resp.Meta.Mundo, sx.vistos())
	}
}

func TestMundoRitmoOcupado(t *testing.T) {
	sx := nuevoSxMundo(t)
	s := servicioMundo(sx.URL, &modeloMundo{busqueda: "zh: 铆钉包\nen: bag"})
	s.Ritmo = &Ritmo{Intervalo: time.Millisecond, EsperaMax: time.Second}
	// Cuando llega el pedido en chino, la fila se llena: el inglés ya no entra.
	sx.alPedido = func(lang string) {
		if lang == "zh-CN" {
			s.Ritmo.mu.Lock()
			s.Ritmo.proximo = time.Now().Add(time.Hour)
			s.Ritmo.mu.Unlock()
		}
	}
	resp, err := s.Search(context.Background(), Query{Query: "cartera", Mundo: "zh,en"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(resp.Meta.AvisoMundo, "inglés: el ritmo estaba ocupado") || !reflect.DeepEqual(resp.Meta.Mundo, []string{"zh"}) {
		t.Fatalf("meta = %+v", resp.Meta)
	}
	if porURL(resp.Results)["https://base.example/"].URL == "" || porURL(resp.Results)["https://zh.example/"].URL == "" {
		t.Fatalf("faltan la base o el chino: %+v", resp.Results)
	}
}

func TestMundoSinPrivados(t *testing.T) {
	sx := nuevoSxMundo(t)
	s := servicioMundo(sx.URL, &modeloMundo{busqueda: "zh: 铆钉包"})
	s.EngineTokens = map[string][]string{"secretaria": {"tok"}}
	if _, err := s.Search(WithCaller(context.Background(), "secretaria"), Query{Query: "cartera", Mundo: "zh"}); err != nil {
		t.Fatal(err)
	}
	for _, p := range sx.vistos() {
		if (p.lang == "es") != (p.tokens == "tok") {
			t.Fatalf("la base lleva el token y las de afuera no: %+v", sx.vistos())
		}
	}
}

func TestMundoReponeLaMarca(t *testing.T) {
	sx := nuevoSxMundo(t)
	s := servicioMundo(sx.URL, &modeloMundo{busqueda: "zh: 包"})
	if _, err := s.Search(context.Background(), Query{Query: "cartera Jazmín Chebar", Mundo: "zh"}); err != nil {
		t.Fatal(err)
	}
	for _, p := range sx.vistos() {
		if p.lang == "zh-CN" && p.q != "包 Jazmín Chebar" {
			t.Fatalf("búsqueda en chino = %q", p.q)
		}
	}
}

func TestMundoUsaLaCacheDeTraducciones(t *testing.T) {
	sx := nuevoSxMundo(t)
	m := &modeloMundo{busqueda: "zh: 铆钉包"}
	s := servicioMundo(sx.URL, m)
	for i := 0; i < 2; i++ {
		if _, err := s.Search(context.Background(), Query{Query: "cartera", Mundo: "zh"}); err != nil {
			t.Fatal(err)
		}
	}
	if m.nBusqueda.Load() != 1 || m.nResult.Load() != 1 {
		t.Fatalf("pedidos al modelo: búsqueda %d, resultados %d; quiero 1 y 1", m.nBusqueda.Load(), m.nResult.Load())
	}
}

func TestMundoPagina2Avisa(t *testing.T) {
	sx := nuevoSxMundo(t)
	m := &modeloMundo{busqueda: "zh: 铆钉包"}
	resp, err := servicioMundo(sx.URL, m).Search(context.Background(), Query{Query: "cartera", Mundo: "zh", Page: 2})
	if err != nil {
		t.Fatal(err)
	}
	if m.nBusqueda.Load() != 0 || !strings.Contains(resp.Meta.AvisoMundo, "primera página") {
		t.Fatalf("pedidos %d, meta %+v", m.nBusqueda.Load(), resp.Meta)
	}
}

func TestMundoGuardaLaBusquedaTraducida(t *testing.T) {
	sx := nuevoSxMundo(t)
	s := servicioMundo(sx.URL, &modeloMundo{busqueda: "zh: 铆钉包"})
	mem := &memoriaFalsa{}
	s.Memoria = mem
	if _, err := s.Search(context.Background(), Query{Query: "cartera", Mundo: "zh"}); err != nil {
		t.Fatal(err)
	}
	encontrada := false
	for _, l := range mem.llamadas {
		if l.consulta == "铆钉包" && l.idioma == "zh-CN" {
			encontrada = true
		}
	}
	if !encontrada {
		t.Fatalf("memoria = %+v", mem.llamadas)
	}
	mem2 := &memoriaFalsa{}
	s2 := servicioMundo(sx.URL, &modeloMundo{busqueda: "zh: 铆钉包"})
	s2.Memoria = mem2
	if _, err := s2.Search(context.Background(), Query{Query: "otra", Mundo: "zh", NoGuardar: true}); err != nil {
		t.Fatal(err)
	}
	if mem2.total() != 0 {
		t.Fatalf("con NoGuardar se guardó: %+v", mem2.llamadas)
	}
}

func TestSinMundoNoCambia(t *testing.T) {
	sx := nuevoSxMundo(t)
	m := &modeloMundo{busqueda: "zh: 铆钉包"}
	resp, err := servicioMundo(sx.URL, m).Search(context.Background(), Query{Query: "cartera"})
	if err != nil {
		t.Fatal(err)
	}
	if m.nBusqueda.Load() != 0 || resp.Meta.Mundo != nil || resp.Meta.AvisoMundo != "" || len(resp.Results) != 2 {
		t.Fatalf("meta %+v, %d resultados", resp.Meta, len(resp.Results))
	}
}

func TestMezclarRespetaElOrdenDeLaBase(t *testing.T) {
	// La base viene reordenada (por ejemplo, orden=familias): 1 antes que 5.
	base := []searx.Result{{URL: "a", Score: 1}, {URL: "b", Score: 5}}
	afuera := []searx.Result{{URL: "y", Score: 2}, {URL: "z", Score: 3}, {URL: "a", Score: 9}}
	if got, want := urls(mezclar(base, afuera)), []string{"a", "b", "z", "y"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("mezclar = %v, quiero %v", got, want)
	}
}

// Los primeros 10 de siempre no se mueven aunque lo de afuera puntúe más;
// desde ahí se intercalan por puntaje.
func TestMundoDespuesDeLos10DeBase(t *testing.T) {
	var base []searx.Result
	var want []string
	for i := range 12 {
		base = append(base, searx.Result{URL: fmt.Sprintf("b%d", i+1), Score: float64(12 - i)})
	}
	afuera := []searx.Result{{URL: "bajo", Score: 1.5}, {URL: "alto", Score: 99}}
	for i := range 10 {
		want = append(want, fmt.Sprintf("b%d", i+1))
	}
	want = append(want, "alto", "b11", "bajo", "b12")
	out := mezclar(base, afuera)
	if got := urls(out); !reflect.DeepEqual(got, want) {
		t.Fatalf("mezclar = %v, quiero %v", got, want)
	}
	for i, r := range out {
		if r.Rank != i+1 {
			t.Fatalf("rank %d en el puesto %d", r.Rank, i+1)
		}
	}
}

func urls(rs []searx.Result) []string {
	var out []string
	for _, r := range rs {
		out = append(out, r.URL)
	}
	return out
}

// modeloQueEspera traduce los resultados recién cuando SearXNG recibió la
// búsqueda en inglés: si el mundo traduce un idioma antes de buscar el
// siguiente, se traba hasta el tope.
type modeloQueEspera struct {
	modeloMundo
	llegoEn chan struct{}
}

func (m *modeloQueEspera) Complete(ctx context.Context, prompt string) (string, error) {
	if !strings.Contains(prompt, "Traducí esta búsqueda") {
		select {
		case <-m.llegoEn:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	return m.modeloMundo.Complete(ctx, prompt)
}

func TestMundoTraduceMientrasBusca(t *testing.T) {
	sx := nuevoSxMundo(t)
	m := &modeloQueEspera{modeloMundo: modeloMundo{busqueda: "zh: 铆钉包\nen: bag"}, llegoEn: make(chan struct{})}
	var una sync.Once
	sx.alPedido = func(lang string) {
		if lang == "en" {
			una.Do(func() { close(m.llegoEn) })
		}
	}
	s := servicioMundo(sx.URL, m)
	s.MundoTimeout = time.Second
	resp, err := s.Search(context.Background(), Query{Query: "cartera", Mundo: "zh,en"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Meta.AvisoMundo != "" || porURL(resp.Results)["https://zh.example/"].TituloOriginal == "" {
		t.Fatalf("aviso %q; zh = %+v", resp.Meta.AvisoMundo, porURL(resp.Results)["https://zh.example/"])
	}
}
