// Package memoria guarda en Postgres lo que traen los buscadores, para que
// Searchgirl no se olvide de lo que ya encontró. Nunca guarda quién buscó: ni
// cliente, ni token, ni usuario, ni IP, ni hora, ni cuántas veces. Sólo la
// búsqueda, sus resultados, de qué motores salió cada uno y el día.
//
// Guardar nunca demora una búsqueda: encola y vuelve. Un worker (Run) escribe
// en segundo plano; si la base está caída o lenta, lo que no entra en la cola
// se descarta y el log lo dice, como mucho una vez por minuto.
package memoria

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/diegoparras/searchgirl/internal/searx"
)

//go:embed migraciones/*.sql
var migraciones embed.FS

// capCola es cuántas búsquedas esperan a ser escritas antes de descartar.
const capCola = 256

type registro struct {
	consulta, categoria, idioma string
	pagina                      int
	resultados                  []searx.Result
	dia                         time.Time
}

// Store es la memoria. Se crea con Abrir y escribe mientras corre Run.
type Store struct {
	pool *pgxpool.Pool
	dias int
	log  io.Writer
	cola chan registro

	descartadas atomic.Int64
	ultimoError atomic.Pointer[string]
	reintento   time.Duration
	// limite es lo más que puede tardar cada operación con la base: una base
	// que acepta la conexión y no contesta no traba al worker.
	limite time.Duration
	ahora  func() time.Time
}

// Abrir prepara la memoria sin conectarse todavía: con la base caída,
// Searchgirl arranca igual. Sólo falla si la URL está mal escrita. dias es
// después de cuánto se olvida lo que nadie volvió a ver.
func Abrir(url string, dias int, log io.Writer) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("SEARCHGIRL_DATABASE_URL inválida")
	}
	cfg.MaxConns = 4
	cfg.ConnConfig.ConnectTimeout = 10 * time.Second
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		return nil, fmt.Errorf("memoria: %w", err)
	}
	if dias <= 0 {
		dias = 180
	}
	if log == nil {
		log = io.Discard
	}
	return &Store{
		pool:      pool,
		dias:      dias,
		log:       log,
		cola:      make(chan registro, capCola),
		reintento: 30 * time.Second,
		limite:    30 * time.Second,
		ahora:     time.Now,
	}, nil
}

// Close cierra las conexiones.
func (s *Store) Close() { s.pool.Close() }

// Guardar encola una búsqueda real con sus resultados. Nunca bloquea. No
// recibe quién buscó: no hay forma de guardarlo.
func (s *Store) Guardar(consulta, categoria, idioma string, pagina int, resultados []searx.Result) {
	r := registro{consulta, categoria, idioma, pagina, resultados, s.hoy()}
	select {
	case s.cola <- r:
	default:
		s.descartadas.Add(1)
	}
}

func (s *Store) hoy() time.Time {
	y, m, d := s.ahora().UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// informarDescartes avisa en una línea cuántas búsquedas se descartaron desde
// el último aviso (cola llena o error al escribir), con el último error si lo
// hubo. Sin descartes, no dice nada.
func (s *Store) informarDescartes() {
	n := s.descartadas.Swap(0)
	e := s.ultimoError.Swap(nil)
	if n == 0 {
		return
	}
	if e != nil {
		fmt.Fprintf(s.log, "searchgirl: memoria: descarté %d búsquedas (cola llena o base caída); último error: %s\n", n, *e)
		return
	}
	fmt.Fprintf(s.log, "searchgirl: memoria: descarté %d búsquedas (cola llena o base caída)\n", n)
}

// escribirDeCola escribe un registro con tiempo máximo. Si falla, cuenta como
// descarte: el aviso sale una vez por minuto, no una línea por búsqueda.
func (s *Store) escribirDeCola(ctx context.Context, r registro) {
	ctx, cancel := context.WithTimeout(ctx, s.limite)
	defer cancel()
	if err := s.Escribir(ctx, r.consulta, r.categoria, r.idioma, r.pagina, r.resultados, r.dia); err != nil {
		s.descartadas.Add(1)
		msg := err.Error()
		s.ultimoError.Store(&msg)
	}
}

// Run migra la base (reintentando mientras no responda), escribe lo que llega
// a la cola, olvida lo viejo una vez por día y avisa los descartes una vez
// por minuto. Vuelve cuando se cancela ctx.
func (s *Store) Run(ctx context.Context) {
	aviso := time.NewTicker(time.Minute)
	defer aviso.Stop()
	for {
		mctx, cancel := context.WithTimeout(ctx, s.limite)
		err := s.Migrar(mctx)
		cancel()
		if err == nil {
			break
		}
		fmt.Fprintf(s.log, "searchgirl: memoria: la base no responde, reintento en %s: %v\n", s.reintento, err)
		select {
		case <-ctx.Done():
			return
		case <-aviso.C:
			s.informarDescartes()
		case <-time.After(s.reintento):
		}
	}
	fmt.Fprintf(s.log, "searchgirl: memoria activa (olvida a los %d días)\n", s.dias)
	s.purgar(ctx)
	olvido := time.NewTicker(24 * time.Hour)
	defer olvido.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case r := <-s.cola:
			s.escribirDeCola(ctx, r)
		case <-aviso.C:
			s.informarDescartes()
		case <-olvido.C:
			s.purgar(ctx)
		}
	}
}

func (s *Store) purgar(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 5*s.limite)
	defer cancel()
	if _, err := s.Purgar(ctx, s.hoy()); err != nil {
		fmt.Fprintf(s.log, "searchgirl: memoria: no pude olvidar lo viejo: %v\n", err)
	}
}

// Migrar aplica las migraciones embebidas que falten, en orden.
func (s *Store) Migrar(ctx context.Context) error {
	if _, err := s.pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS memoria_version (version int NOT NULL)`); err != nil {
		return err
	}
	var actual int
	if err := s.pool.QueryRow(ctx, `SELECT coalesce(max(version), 0) FROM memoria_version`).Scan(&actual); err != nil {
		return err
	}
	nombres, err := fs.Glob(migraciones, "migraciones/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(nombres)
	for _, n := range nombres {
		base := strings.TrimPrefix(n, "migraciones/")
		v, err := strconv.Atoi(strings.SplitN(base, "_", 2)[0])
		if err != nil {
			return fmt.Errorf("migración sin número: %s", base)
		}
		if v <= actual {
			continue
		}
		sql, err := migraciones.ReadFile(n)
		if err != nil {
			return err
		}
		err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, string(sql)); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `INSERT INTO memoria_version (version) VALUES ($1)`, v)
			return err
		})
		if err != nil {
			return fmt.Errorf("migración %s: %w", base, err)
		}
	}
	return nil
}

// Escribir guarda una búsqueda con sus resultados en una transacción. Repetir
// la misma búsqueda el mismo día actualiza puesto y motores sin sumar filas.
func (s *Store) Escribir(ctx context.Context, consulta, categoria, idioma string, pagina int, resultados []searx.Result, dia time.Time) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// Primero se busca y sólo se inserta si falta: un INSERT ... ON CONFLICT
		// gasta un número de la secuencia aunque no inserte, y los huecos
		// dirían cuántas veces se buscó algo. Hay un solo escritor (el worker).
		var id int64
		c := NormalizarConsulta(consulta)
		err := tx.QueryRow(ctx, `
			SELECT id FROM busquedas WHERE consulta = $1 AND categoria = $2 AND idioma = $3 AND pagina = $4`,
			c, categoria, idioma, pagina).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `
				INSERT INTO busquedas (consulta, categoria, idioma, pagina) VALUES ($1, $2, $3, $4)
				RETURNING id`, c, categoria, idioma, pagina).Scan(&id)
		}
		if err != nil {
			return err
		}
		b := &pgx.Batch{}
		vistas := map[string]bool{}
		for i, r := range resultados {
			u := NormalizarURL(r.URL)
			if u == "" || vistas[u] {
				continue
			}
			vistas[u] = true
			motores := r.Engines
			if motores == nil {
				motores = []string{}
			}
			b.Queue(`
				INSERT INTO resultados (url, dominio, titulo, resumen, primer_dia, ultimo_dia)
				VALUES ($1, $2, $3, $4, $5, $5)
				ON CONFLICT (url) DO UPDATE SET
					dominio = EXCLUDED.dominio, titulo = EXCLUDED.titulo, resumen = EXCLUDED.resumen,
					primer_dia = least(resultados.primer_dia, EXCLUDED.primer_dia),
					ultimo_dia = greatest(resultados.ultimo_dia, EXCLUDED.ultimo_dia)`,
				u, dominio(u), r.Title, r.Snippet, dia)
			b.Queue(`
				INSERT INTO apariciones (busqueda_id, url, dia, puesto, motores) VALUES ($1, $2, $3, $4, $5)
				ON CONFLICT (busqueda_id, url, dia) DO UPDATE SET puesto = EXCLUDED.puesto, motores = EXCLUDED.motores`,
				id, u, dia, i+1, motores)
		}
		return tx.SendBatch(ctx, b).Close()
	})
}

// Purgar olvida las apariciones de hace más de s.dias días y lo que queda
// huérfano: resultados que nadie volvió a traer y búsquedas sin apariciones.
// Devuelve cuántas filas borró en total.
func (s *Store) Purgar(ctx context.Context, hoy time.Time) (int64, error) {
	limite := hoy.AddDate(0, 0, -s.dias)
	var total int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		for _, q := range []string{
			`DELETE FROM apariciones WHERE dia < $1`,
			`DELETE FROM resultados r WHERE r.ultimo_dia < $1
				AND NOT EXISTS (SELECT 1 FROM apariciones a WHERE a.url = r.url)`,
			`DELETE FROM busquedas b WHERE NOT EXISTS (SELECT 1 FROM apariciones a WHERE a.busqueda_id = b.id)`,
		} {
			var args []any
			if strings.Contains(q, "$1") {
				args = []any{limite}
			}
			tag, err := tx.Exec(ctx, q, args...)
			if err != nil {
				return err
			}
			total += tag.RowsAffected()
		}
		return nil
	})
	return total, err
}
