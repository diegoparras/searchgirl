package memoria

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/diegoparras/searchgirl/internal/searx"
)

// baseDePrueba devuelve una URL que apunta a un esquema propio de este test
// (se borra al terminar). Sin SEARCHGIRL_TEST_DATABASE_URL, el test se saltea.
func baseDePrueba(t *testing.T) string {
	t.Helper()
	raw := os.Getenv("SEARCHGIRL_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("sin SEARCHGIRL_TEST_DATABASE_URL")
	}
	esquema := fmt.Sprintf("t_%d", rand.Int64())
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, raw)
	if err != nil {
		t.Fatalf("conectar: %v", err)
	}
	if _, err := conn.Exec(ctx, "CREATE SCHEMA "+esquema); err != nil {
		t.Fatalf("crear esquema: %v", err)
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(context.Background(), "DROP SCHEMA "+esquema+" CASCADE")
		_ = conn.Close(context.Background())
	})
	u, _ := url.Parse(raw)
	q := u.Query()
	q.Set("search_path", esquema)
	u.RawQuery = q.Encode()
	return u.String()
}

func abrirMigrada(t *testing.T) *Store {
	t.Helper()
	s, err := Abrir(baseDePrueba(t), 180, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if err := s.Migrar(context.Background()); err != nil {
		t.Fatalf("Migrar: %v", err)
	}
	return s
}

func contar(t *testing.T, s *Store, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

var dos = []searx.Result{
	{URL: "https://www.uno.com/a#x", Title: "Uno", Snippet: "primero", Engines: []string{"bing"}},
	{URL: "https://dos.com/b", Title: "Dos", Snippet: "segundo", Engines: []string{"brave", "google cse"}},
}

func dia(s string) time.Time {
	d, _ := time.Parse("2006-01-02", s)
	return d
}

func TestEscribirRepetidoMismoDia(t *testing.T) {
	s := abrirMigrada(t)
	ctx := context.Background()
	for range 2 {
		if err := s.Escribir(ctx, "Jazmín Chebar", "general", "es", 1, dos, dia("2026-12-22")); err != nil {
			t.Fatal(err)
		}
	}
	if n := contar(t, s, "SELECT count(*) FROM busquedas"); n != 1 {
		t.Fatalf("busquedas = %d, quiero 1", n)
	}
	if n := contar(t, s, "SELECT count(*) FROM apariciones"); n != 2 {
		t.Fatalf("apariciones = %d, quiero 2", n)
	}
	if n := contar(t, s, "SELECT count(*) FROM resultados WHERE url = 'https://uno.com/a'"); n != 1 {
		t.Fatal("la URL no quedó normalizada")
	}
	if n := contar(t, s, "SELECT count(*) FROM busquedas WHERE consulta = 'jazmín chebar'"); n != 1 {
		t.Fatal("la consulta no quedó normalizada")
	}
}

func TestEscribirOtroDia(t *testing.T) {
	s := abrirMigrada(t)
	ctx := context.Background()
	_ = s.Escribir(ctx, "q", "general", "es", 1, dos[:1], dia("2026-12-22"))
	if err := s.Escribir(ctx, "q", "general", "es", 1, dos[:1], dia("2026-12-23")); err != nil {
		t.Fatal(err)
	}
	var primero, ultimo time.Time
	if err := s.pool.QueryRow(ctx, "SELECT primer_dia, ultimo_dia FROM resultados").Scan(&primero, &ultimo); err != nil {
		t.Fatal(err)
	}
	if !primero.Equal(dia("2026-12-22")) || !ultimo.Equal(dia("2026-12-23")) {
		t.Fatalf("primer_dia %v, ultimo_dia %v", primero, ultimo)
	}
	if n := contar(t, s, "SELECT count(*) FROM apariciones"); n != 2 {
		t.Fatalf("apariciones = %d, quiero 2", n)
	}
}

// La privacidad no depende de la buena voluntad: las tablas no tienen dónde
// guardar quién buscó ni a qué hora.
func TestNoHayColumnasDeQuien(t *testing.T) {
	s := abrirMigrada(t)
	rows, err := s.pool.Query(context.Background(), `
		SELECT table_name, column_name, data_type FROM information_schema.columns
		WHERE table_schema = current_schema()`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	prohibidas := []string{"cliente", "caller", "token", "usuario", "user", "ip"}
	n := 0
	for rows.Next() {
		var tabla, col, tipo string
		if err := rows.Scan(&tabla, &col, &tipo); err != nil {
			t.Fatal(err)
		}
		n++
		for _, p := range prohibidas {
			if col == p || strings.HasPrefix(col, p+"_") || strings.HasSuffix(col, "_"+p) {
				t.Errorf("%s.%s: columna de quién buscó", tabla, col)
			}
		}
		if strings.HasPrefix(tipo, "timestamp") || strings.HasPrefix(tipo, "time ") {
			t.Errorf("%s.%s es %s: sólo se guarda el día", tabla, col, tipo)
		}
	}
	if n == 0 {
		t.Fatal("no encontré columnas: ¿se aplicó la migración?")
	}
}

func TestPurgar(t *testing.T) {
	s := abrirMigrada(t)
	ctx := context.Background()
	hoy := dia("2026-12-22")
	vieja := []searx.Result{{URL: "https://vieja.com", Engines: []string{"bing"}}}
	nueva := []searx.Result{{URL: "https://nueva.com", Engines: []string{"bing"}}}
	_ = s.Escribir(ctx, "vieja", "general", "es", 1, vieja, hoy.AddDate(0, 0, -181))
	_ = s.Escribir(ctx, "nueva", "general", "es", 1, nueva, hoy.AddDate(0, 0, -179))
	if _, err := s.Purgar(ctx, hoy); err != nil {
		t.Fatal(err)
	}
	if n := contar(t, s, "SELECT count(*) FROM busquedas WHERE consulta = 'vieja'"); n != 0 {
		t.Error("quedó la búsqueda vieja")
	}
	if n := contar(t, s, "SELECT count(*) FROM resultados WHERE url = 'https://vieja.com'"); n != 0 {
		t.Error("quedó el resultado viejo")
	}
	if n := contar(t, s, "SELECT count(*) FROM apariciones"); n != 1 {
		t.Errorf("apariciones = %d, quiero 1 (la de hace 179 días)", n)
	}
	if n := contar(t, s, "SELECT count(*) FROM busquedas WHERE consulta = 'nueva'"); n != 1 {
		t.Error("se borró la búsqueda de hace 179 días")
	}
}

// Sin worker corriendo (base caída o lenta), Guardar nunca bloquea: lo que no
// entra en la cola se descarta, y el aviso sale en una sola línea.
func TestGuardarNoBloquea(t *testing.T) {
	var log bytes.Buffer
	s, err := Abrir("postgres://nadie@127.0.0.1:1/x", 180, &log)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	inicio := time.Now()
	for range 1000 {
		s.Guardar("q", "general", "es", 1, dos)
	}
	if d := time.Since(inicio); d > time.Second {
		t.Fatalf("1000 Guardar tardaron %v", d)
	}
	s.informarDescartes()
	lineas := strings.Split(strings.TrimSpace(log.String()), "\n")
	if len(lineas) != 1 || !strings.Contains(lineas[0], fmt.Sprint(1000-capCola)) {
		t.Fatalf("log = %q", log.String())
	}
	if strings.Contains(log.String(), "\"q\"") {
		t.Fatal("el log incluye la consulta")
	}
	s.informarDescartes()
	if n := strings.Count(strings.TrimSpace(log.String()), "\n"); n != 0 {
		t.Fatal("sin descartes nuevos no tiene que avisar de nuevo")
	}
}

// proxyQueVuelve simula una base caída: corta toda conexión hasta que se le
// dice que "vuelva", y desde ahí reenvía a la base real.
type proxyQueVuelve struct {
	ln      net.Listener
	destino string
	arriba  atomic.Bool
	wg      sync.WaitGroup
}

func nuevoProxy(t *testing.T, destino string) *proxyQueVuelve {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &proxyQueVuelve{ln: ln, destino: destino}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			if !p.arriba.Load() {
				_ = c.Close()
				continue
			}
			p.wg.Add(1)
			go func() {
				defer p.wg.Done()
				d, err := net.Dial("tcp", destino)
				if err != nil {
					_ = c.Close()
					return
				}
				go func() { _, _ = io.Copy(d, c); _ = d.Close() }()
				_, _ = io.Copy(c, d)
				_ = c.Close()
			}()
		}
	}()
	t.Cleanup(func() { _ = ln.Close() })
	return p
}

func TestRunMigraYGuardaCuandoVuelveLaBase(t *testing.T) {
	raw := baseDePrueba(t)
	u, _ := url.Parse(raw)
	p := nuevoProxy(t, u.Host)
	u.Host = p.ln.Addr().String()

	var log syncBuffer
	s, err := Abrir(u.String(), 180, &log)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.reintento = 50 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.Run(ctx)

	s.Guardar("q", "general", "es", 1, dos)
	time.Sleep(200 * time.Millisecond) // la base sigue caída: Run reintenta sin romperse
	p.arriba.Store(true)

	limite := time.Now().Add(10 * time.Second)
	for time.Now().Before(limite) {
		var n int
		if err := s.pool.QueryRow(context.Background(), "SELECT count(*) FROM apariciones").Scan(&n); err == nil && n == 2 {
			if !strings.Contains(log.String(), "memoria activa") {
				t.Fatalf("log = %q", log.String())
			}
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("no se guardó al volver la base; log = %q", log.String())
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// Si la base se cae después de arrancar, cada búsqueda que no se pudo guardar
// cuenta como descartada y el aviso sigue siendo una sola línea por minuto
// (con el último error), no una por búsqueda.
func TestErroresDeEscrituraCuentanComoDescartes(t *testing.T) {
	var log bytes.Buffer
	s, err := Abrir(baseDePrueba(t), 180, &log)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	if err := s.Migrar(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, "DROP TABLE apariciones"); err != nil {
		t.Fatal(err)
	}
	r := registro{"q", "general", "es", 1, dos, dia("2026-12-22")}
	for range 5 {
		s.escribirDeCola(ctx, r)
	}
	if log.Len() != 0 {
		t.Fatalf("escribió al log antes del aviso: %q", log.String())
	}
	s.informarDescartes()
	lineas := strings.Split(strings.TrimSpace(log.String()), "\n")
	if len(lineas) != 1 || !strings.Contains(lineas[0], "descarté 5") || !strings.Contains(lineas[0], "apariciones") {
		t.Fatalf("log = %q", log.String())
	}
}

// Una base que acepta la conexión y no contesta nunca no puede trabar al
// worker: cada operación tiene un tiempo máximo.
func TestBaseQueNoContestaNoTrabaAlWorker(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close() // acepta y se queda callada
		}
	}()
	var log bytes.Buffer
	s, err := Abrir("postgres://x:y@"+ln.Addr().String()+"/z?sslmode=disable", 180, &log)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.limite = 200 * time.Millisecond
	inicio := time.Now()
	s.escribirDeCola(context.Background(), registro{"q", "general", "es", 1, dos, dia("2026-12-22")})
	if d := time.Since(inicio); d > 3*time.Second {
		t.Fatalf("escribir tardó %v con límite de 200ms", d)
	}
	if s.descartadas.Load() != 1 {
		t.Fatalf("descartadas = %d, quiero 1", s.descartadas.Load())
	}
}

// El id de una búsqueda no puede contar cuántas veces se buscó: repetir una
// búsqueda no gasta números, así entre dos búsquedas nuevas no hay huecos.
func TestIDsSinHuecosPorRepeticiones(t *testing.T) {
	s := abrirMigrada(t)
	ctx := context.Background()
	for range 3 {
		_ = s.Escribir(ctx, "a", "general", "es", 1, dos[:1], dia("2026-12-22"))
	}
	if err := s.Escribir(ctx, "b", "general", "es", 1, dos[:1], dia("2026-12-22")); err != nil {
		t.Fatal(err)
	}
	var a, b int64
	_ = s.pool.QueryRow(ctx, "SELECT id FROM busquedas WHERE consulta = 'a'").Scan(&a)
	_ = s.pool.QueryRow(ctx, "SELECT id FROM busquedas WHERE consulta = 'b'").Scan(&b)
	if b-a != 1 {
		t.Fatalf("id a=%d b=%d: las repeticiones de 'a' dejaron huecos", a, b)
	}
}
