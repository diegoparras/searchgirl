# Banco de prueba y guardado mínimo en Postgres — plan de implementación

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Medir la calidad de Searchgirl con un banco de búsquedas fijo y empezar a guardar en Postgres, sin quién buscó, lo que traen los buscadores.

**Architecture:** Dos piezas independientes. (1) `internal/eval` + subcomando `searchgirl eval`: corre `eval/banco.json` contra la API de una Searchgirl y escribe un reporte con el puesto del primer resultado aceptable por caso y el aporte de cada motor. (2) `internal/memoria`: un guardador con cola en segundo plano que `search.Service` llama después de cada búsqueda real exitosa; escribe en Postgres con pgx, aplica migraciones embebidas y borra lo viejo una vez por día. Sin `SEARCHGIRL_DATABASE_URL` no hay memoria.

**Tech Stack:** Go 1.26, `github.com/jackc/pgx/v5` (pgxpool), Postgres 17 o más nuevo, `encoding/json`, `net/http/httptest`.

**Spec:** `docs/superpowers/specs/2026-12-22-searchgirl-camion-design.md` (etapa 1).

## Global Constraints

- La memoria nunca guarda cliente, token, usuario, IP, hora ni contador de búsquedas. Sólo el día (fecha, sin hora).
- Ninguna línea de log nueva incluye el texto de la búsqueda (regla vigente de `Service.Log`: "Nunca la consulta en sí").
- Sin `SEARCHGIRL_DATABASE_URL`, Searchgirl funciona exactamente como hoy.
- Si Postgres está lento o caído, la búsqueda no espera: lo que no entra en la cola se descarta y el log lo dice.
- Se guarda sólo después de una búsqueda real exitosa con resultados; nunca lo que sale de la caché ni lo que falla.
- Olvido: `SEARCHGIRL_MEMORIA_DIAS`, por defecto `180`.
- El banco se juzga con dominios o prefijos de URL aceptables, sin modelo que juzgue.
- Dos tokens para el banco: `banco` (sin Brave) y `banco-brave` (con Brave); no hay que tocar código para eso, lo decide `SEARCHGIRL_SEARXNG_TOKENS`.
- Versión nueva: `0.7.0`, con su sección en `CHANGELOG.md` (lo exige un test).
- Commits: mensaje con `git commit -F archivo`, terminado en `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`. No se pushea sin el OK de Diego.
- Tests de Go: en Docker vía WSL (`wsl -d Ubuntu bash -lc "cd /mnt/e/Claude/Escriba-Suite/searchgirl && docker run --rm -v \$PWD:/src -w /src -v sg-gomod:/go/pkg/mod golang:1.26.12 sh -c 'go test ./...'"`). Los de Postgres necesitan `SEARCHGIRL_TEST_DATABASE_URL`; sin ella se saltean.

## Review Focus

1. Postgres caído al arrancar Searchgirl: tiene que arrancar igual, buscar igual y empezar a guardar cuando Postgres vuelva (sin reiniciar).
2. Una ráfaga de búsquedas (Custodia) con Postgres lento: ninguna búsqueda se demora; el log informa descartes como mucho una vez por minuto, no una línea por descarte.
3. La misma búsqueda repetida el mismo día por clientes distintos: una sola fila de aparición por resultado; nada en la base distingue a los clientes.
4. URLs con `www.`, mayúsculas en el dominio o `#fragmento`: cuentan como el mismo resultado, tanto en la memoria como al juzgar el banco.
5. La API responde 503 por el ritmo durante el banco: el banco espera lo que dice `Retry-After` y reintenta una vez, en vez de contar el caso como fallido.

---

### Task 1: Juicio del banco (`internal/eval`: banco, aceptables, medición)

**Files:**
- Create: `internal/eval/banco.go`, `internal/eval/medir.go`
- Test: `internal/eval/banco_test.go`, `internal/eval/medir_test.go`

**Interfaces:**
- Produces:
  - `type Caso struct { ID, Tipo, Consulta, Categoria, Idioma string; Aceptables []string }` (tags JSON en minúscula: `id`, `tipo`, `consulta`, `categoria`, `idioma`, `aceptables`)
  - `func CargarBanco(path string) ([]Caso, error)`
  - `func EsAceptable(url string, aceptables []string) bool`
  - `type ResultadoCaso struct { ID string; Puesto int; MotoresAcierto []string; Error string }` (`Puesto` 0 = ningún aceptable en lo devuelto)
  - `func Medir(c Caso, resp *searx.Response) ResultadoCaso`
  - `type Motor struct { Aportes, Unicos, Fallas int }` (`Fallas`: casos en que el motor figura en `Meta.EnginesFailed`)
  - `type Resumen struct { Casos, Top3, Top10, Errores int; MRR float64; PorMotor map[string]Motor }`
  - `func Resumir(rs []ResultadoCaso, respuestas map[string]*searx.Response, casos []Caso) Resumen`

- [ ] **Step 1: Tests que fallan.**
  - `TestEsAceptable`: `"afip.gob.ar"` acepta `https://www.afip.gob.ar/x`, `https://servicios.AFIP.gob.ar/y#z`; no acepta `https://afip.gob.ar.estafa.com/`. `"mercadolibre.com.ar/jazmin"` (con `/`, prefijo de host+ruta sin `www.`) acepta `https://www.mercadolibre.com.ar/jazmin-chebar-cartera` y no `https://www.mercadolibre.com.ar/otra`.
  - `TestCargarBancoValida`: falla con ID repetido, consulta vacía o `aceptables` vacío; carga bien un archivo de dos casos.
  - `TestMedirPuesto`: resultados en puestos 1..5 con el aceptable en el 3 → `Puesto == 3`, `MotoresAcierto` = motores de ese resultado. Sin aceptables → `Puesto == 0`.
  - `TestResumir`: tres casos con puestos 1, 4 y 0 → `Top3 == 1`, `Top10 == 2`, `MRR == (1 + 0.25 + 0) / 3`. `PorMotor`: un motor suma un `Aporte` por cada resultado aceptable del top 10 en el que figura, y un `Unico` cuando es el único motor de ese resultado. Casos con `Error` cuentan en `Errores` y como puesto 0.
- [ ] **Step 2:** Correr `go test ./internal/eval/` → FAIL (no compila).
- [ ] **Step 3: Implementar.** `CargarBanco` lee un JSON `{"casos": [...]}`. `EsAceptable` compara contra host en minúsculas sin `www.` (entrada sin `/`: host igual o subdominio) o contra `host+ruta` sin fragmento (entrada con `/`: prefijo).
- [ ] **Step 4:** `go test ./internal/eval/` → PASS.
- [ ] **Step 5: Commit** `feat(eval): juicio del banco de prueba`.

### Task 2: Subcomando `searchgirl eval`

**Files:**
- Create: `internal/eval/cliente.go`, `cmd/searchgirl/eval.go`
- Modify: `cmd/searchgirl/main.go` (case `"eval"` y línea en `usage()`)
- Test: `internal/eval/cliente_test.go`, `cmd/searchgirl/eval_test.go`

**Interfaces:**
- Consumes: todo lo de Task 1.
- Produces:
  - `func Buscar(ctx context.Context, hc *http.Client, base, token string, c Caso) (*searx.Response, error)`: `GET {base}/api/search?q=&category=&language=` con `Authorization: Bearer {token}`. Ante 503 con `Retry-After`, espera esos segundos (tope 120) y reintenta una sola vez.
  - `func runEval(args []string, stdout, stderr io.Writer) int` en `cmd/searchgirl/eval.go`. Flags: `-base` (obligatorio), `-token-file` (obligatorio; se lee y se recorta, nunca se imprime), `-banco` (default `eval/banco.json`), `-etiqueta` (default `medicion`), `-salida` (default `eval/resultados`).
  - Reporte `{salida}/AAAA-MM-DD-{etiqueta}.json`: `{"fecha","etiqueta","base_host","version","resumen","casos"}`; `base_host` es sólo el host de `-base`.

- [ ] **Step 1: Tests que fallan.**
  - `TestBuscarReintentaTras503`: httptest que responde 503 con `Retry-After: 1` y después 200 → devuelve la respuesta; verifica el encabezado `Authorization`.
  - `TestBuscarNoReintentaDosVeces`: dos 503 seguidos → error.
  - `TestRunEvalEscribeReporte`: httptest con respuestas fijas para un banco de dos casos en un directorio temporal → exit 0, el archivo existe, `resumen.casos == 2`, la salida estándar muestra `top 3`, `top 10` y `MRR`, y ni el archivo ni la salida contienen el token.
  - `TestRunEvalSinBase`: sin `-base` → exit 2 y mensaje de uso.
- [ ] **Step 2:** `go test ./internal/eval/ ./cmd/searchgirl/` → FAIL.
- [ ] **Step 3: Implementar.** Los casos corren de a uno, en orden (el ritmo de Searchgirl ya espacia). Resumen en pantalla: una línea por caso (`id`, puesto o `—`, error) y al final top 3, top 10, MRR, errores y la tabla por motor ordenada por aportes.
- [ ] **Step 4:** `go test ./internal/eval/ ./cmd/searchgirl/` → PASS.
- [ ] **Step 5: Commit** `feat(eval): comando searchgirl eval`.

### Task 3: El banco (`eval/banco.json`)

**Files:**
- Create: `eval/banco.json`, `eval/README.md`
- Test: `internal/eval/banco_test.go` (agregar `TestBancoDelRepoEsValido`)

- [ ] **Step 1: Test que falla.** `TestBancoDelRepoEsValido`: `CargarBanco("../../eval/banco.json")` sin error, al menos 40 casos, y cada `tipo` de esta lista con al menos 3 casos: `sitio`, `dato`, `argentina`, `producto`, `tecnica`, `noticias`, `ingles`, `mundo`.
- [ ] **Step 2:** Correr → FAIL (no existe el archivo).
- [ ] **Step 3: Escribir el banco.** Consultas realistas con respuesta verificable hoy; los `aceptables` son dominios o prefijos estables (organismos, sitios oficiales, documentación). `producto` incluye búsquedas de reventa al estilo Custodia (por ejemplo, Jazmín Chebar en Mercado Libre). `mundo` son consultas en castellano cuya respuesta está en sitios chinos, rusos o coreanos (quedan con puesto 0 hasta la etapa 4: sirven de línea de base). `eval/README.md` explica en pocas líneas cómo correrlo con los dos tokens y que `banco-brave` gasta unas 40 consultas de Brave.
- [ ] **Step 4:** Correr el test → PASS.
- [ ] **Step 5: Commit** `feat(eval): banco de 40 búsquedas`.

### Task 4: Memoria en Postgres (`internal/memoria`)

**Files:**
- Create: `internal/memoria/memoria.go`, `internal/memoria/normalizar.go`, `internal/memoria/migraciones/001_inicial.sql`
- Modify: `go.mod`, `go.sum` (`go get github.com/jackc/pgx/v5@latest`), `.github/workflows/ci.yml` (servicio `postgres` en el job `test` y `SEARCHGIRL_TEST_DATABASE_URL`)
- Test: `internal/memoria/normalizar_test.go`, `internal/memoria/memoria_test.go`

**Interfaces:**
- Produces:
  - `func NormalizarConsulta(s string) string` (minúsculas, sin espacios de más)
  - `func NormalizarURL(s string) string` (dominio en minúsculas, sin `www.`, sin fragmento; el resto igual)
  - `type Store struct` con `func Abrir(url string, dias int, log io.Writer) (*Store, error)` (sólo arma el pool, no conecta), `func (s *Store) Run(ctx context.Context)`, `func (s *Store) Guardar(consulta, categoria, idioma string, pagina int, resultados []searx.Result)`, `func (s *Store) Escribir(ctx context.Context, consulta, categoria, idioma string, pagina int, resultados []searx.Result, dia time.Time) error`, `func (s *Store) Purgar(ctx context.Context, hoy time.Time) (int64, error)`.
- Tablas (`001_inicial.sql`):
  - `busquedas(id bigserial PK, consulta, categoria, idioma text NOT NULL, pagina int NOT NULL, UNIQUE (consulta, categoria, idioma, pagina))`
  - `resultados(url text PK, dominio, titulo, resumen text, primer_dia date NOT NULL, ultimo_dia date NOT NULL)`
  - `apariciones(busqueda_id bigint REFERENCES busquedas ON DELETE CASCADE, url text REFERENCES resultados ON DELETE CASCADE, dia date NOT NULL, puesto int NOT NULL, motores text[] NOT NULL, PRIMARY KEY (busqueda_id, url, dia))`
  - `memoria_version(version int NOT NULL)` para las migraciones.

- [ ] **Step 1: Tests que fallan.**
  - `TestNormalizarURL` y `TestNormalizarConsulta` (sin base).
  - Con base (se saltean si `SEARCHGIRL_TEST_DATABASE_URL` está vacía; cada test usa un esquema propio y lo borra):
    - `TestEscribirRepetidoMismoDia`: escribir dos veces la misma búsqueda el mismo día → 1 fila en `busquedas`, 1 por resultado en `apariciones`.
    - `TestEscribirOtroDia`: al día siguiente → `primer_dia` queda, `ultimo_dia` avanza, 2 apariciones.
    - `TestNoHayColumnasDeQuien`: ninguna columna de las tablas se llama `cliente`, `caller`, `token`, `usuario`, `ip` ni es de tipo `timestamp`/`timestamptz`.
    - `TestPurgar`: con `dias = 180`, una aparición de hace 181 días se borra junto con el resultado y la búsqueda que quedan huérfanos; una de hace 179 días queda.
    - `TestGuardarNoBloquea`: con el worker sin correr, 1000 llamadas a `Guardar` vuelven enseguida (la cola descarta) y el log dice cuántas se descartaron en una sola línea.
    - `TestRunMigraYGuardaCuandoVuelveLaBase`: `Run` con una URL que todavía no responde no entra en pánico; al apuntar a una base válida aplica la migración y escribe lo que llega a la cola.
- [ ] **Step 2:** Correr → FAIL.
- [ ] **Step 3: Implementar.** Cola con capacidad 256; `Guardar` estampa el día (`time.Now().UTC()` truncado a fecha) al encolar y nunca bloquea. `Run`: aplica migraciones (si falla, reintenta cada 30 s; hasta lograrlo, lo encolado se descarta), después consume la cola con `Escribir` (una transacción por búsqueda; upsert de `resultados` actualiza título, resumen y `ultimo_dia`; upsert de `apariciones` reemplaza puesto y motores) y corre `Purgar` al arrancar y cada 24 h. Logs: `searchgirl: memoria activa (olvida a los N días)`, `searchgirl: memoria: no pude guardar: <error>` y `searchgirl: memoria: descarté N búsquedas (cola llena o base caída)` como mucho una vez por minuto. Ninguno incluye la consulta.
- [ ] **Step 4:** Correr con Postgres de prueba: `wsl -d Ubuntu bash -lc "docker network create sgtest 2>/dev/null; docker run -d --rm --name sgpg --network sgtest -e POSTGRES_PASSWORD=test postgres:17"` y los tests con `--network sgtest -e SEARCHGIRL_TEST_DATABASE_URL=postgres://postgres:test@sgpg:5432/postgres?sslmode=disable` → PASS. Parar `sgpg` al terminar.
- [ ] **Step 5:** En CI: servicio `postgres:17` en el job `test` con `SEARCHGIRL_TEST_DATABASE_URL` apuntando a él; `govulncheck` limpio con pgx.
- [ ] **Step 6: Commit** `feat(memoria): guardado mínimo en Postgres`.

### Task 5: Conectar la memoria a la búsqueda

**Files:**
- Modify: `internal/search/service.go` (campo `Memoria`, llamada en el closure de `SearchCache.Do`), `cmd/searchgirl/serve.go` (abrir y arrancar el `Store` si hay `SEARCHGIRL_DATABASE_URL`)
- Test: `internal/search/service_test.go`

**Interfaces:**
- Consumes: `memoria.Abrir`, `(*Store).Run`, `(*Store).Guardar` de Task 4.
- Produces: en `search`, `type Memoria interface { Guardar(consulta, categoria, idioma string, pagina int, resultados []searx.Result) }` y el campo `Service.Memoria Memoria` (nil = sin memoria). La interfaz no recibe el cliente: no hay forma de pasárselo.

- [ ] **Step 1: Tests que fallan** con una `Memoria` falsa que anota las llamadas:
  - `TestMemoriaGuardaBusquedaReal`: una búsqueda exitosa → una llamada con consulta, categoría, idioma, página y resultados.
  - `TestMemoriaNoGuardaCache`: la misma búsqueda dos veces → una sola llamada.
  - `TestMemoriaNoGuardaFallas`: SearXNG devuelve error, o el ritmo responde `ErrOcupado` → ninguna llamada.
  - `TestMemoriaNoGuardaVacias`: respuesta sin resultados → ninguna llamada.
- [ ] **Step 2:** `go test ./internal/search/` → FAIL.
- [ ] **Step 3: Implementar.** En el closure, después de `s.searchSplit` sin error y con resultados, `s.Memoria.Guardar(params.Query, params.Category, params.Language, params.Page, resp.Results)` si `s.Memoria != nil`. En `serve.go`: si `SEARCHGIRL_DATABASE_URL` no está vacía, `memoria.Abrir(url, envInt("SEARCHGIRL_MEMORIA_DIAS", 180), os.Stderr)`, `go store.Run(ctx)` y `svc.Memoria = store`; si `Abrir` devuelve error (URL mal escrita), log y seguir sin memoria.
- [ ] **Step 4:** `go test ./...` → PASS.
- [ ] **Step 5: Commit** `feat(memoria): la búsqueda guarda en la memoria`.

### Task 6: Versión 0.7.0, documentación y compose

**Files:**
- Modify: `cmd/searchgirl/main.go` (`version = "0.7.0"` y variables nuevas en `usage()`), `CHANGELOG.md` (sección `## [0.7.0] — <fecha>`), `README.md` (filas `SEARCHGIRL_DATABASE_URL` y `SEARCHGIRL_MEMORIA_DIAS`, y una sección corta "Banco de prueba"), `DEPLOY.md` (cómo crear Postgres en EasyPanel y conectarlo), `docker-compose.yml` (servicio `postgres` opcional con `profiles: [memoria]` y volumen propio)

- [ ] **Step 1:** Escribir los cambios. CHANGELOG en el tono de los anteriores: qué es la memoria, qué no guarda nunca, que es opcional, y el comando `searchgirl eval`.
- [ ] **Step 2:** `go test ./...` → PASS (incluye el test que exige la sección del CHANGELOG) y `go vet ./...` limpio.
- [ ] **Step 3: Commit** `chore: 0.7.0 — banco de prueba y memoria mínima`.

### Después del código (con Diego, un paso por mensaje)

1. Push, CI verde, deploy de 0.7.0 (con su OK).
2. Diego crea el servicio Postgres en EasyPanel y carga `SEARCHGIRL_DATABASE_URL`; verificar en el log `memoria activa`.
3. Diego crea los tokens `banco` y `banco-brave`, agrega `banco-brave:` en `SEARCHGIRL_SEARXNG_TOKENS` y deja los tokens en archivos locales.
4. Medición inicial con `banco-brave` antes del 1 de enero: `searchgirl eval -base https://searchgirl.go.websiteonline.org -token-file <archivo> -etiqueta inicial-con-brave`, y otra con `banco`. Commit de los reportes.
