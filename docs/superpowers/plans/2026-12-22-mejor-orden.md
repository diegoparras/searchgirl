# Etapa 3: mejor orden — plan de implementación

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Que el puntaje cuente familias de índice y que un cliente pueda pedir que el modelo local reordene los primeros 20, medido con el banco.

**Architecture:** El orden se aplica en `internal/search` después de `searchSplit`, dentro de la función que va a la caché, y después de mandar los resultados a la memoria (que guarda el orden de SearXNG). El modelo entra al servicio por una interfaz chica (`Modelo`) que cumple `*llm.Store`. El banco pasa `orden` como parámetro de la API.

**Tech Stack:** Go 1.26, sin dependencias nuevas.

**Spec:** `docs/superpowers/specs/2026-12-22-searchgirl-orden-design.md`

## Global Constraints

- Tests en Go: `wsl -d Ubuntu bash -lc "docker run --rm -v /mnt/e/Claude/Escriba-Suite/searchgirl:/src -v sg-gomod:/go/pkg/mod -v sg-gocache:/root/.cache/go-build -w /src golang:1.26 sh -c '<comando>'"`.
- `gofmt -w` sólo sobre los archivos tocados (el resto da ruido por CRLF).
- Comentarios y mensajes en castellano rioplatense, como el resto del paquete.
- Commits con `git commit -F archivo` y la línea `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- Nunca se guarda quién buscó. La memoria sigue recibiendo el orden de SearXNG.
- La página no manda `orden`; no se toca `internal/web`.
- De fábrica: `familias` de `SEARCHGIRL_FAMILIAS` = `google:google,startpage;bing:bing,duckduckgo,yahoo;brave:brave,braveapi`; `SEARCHGIRL_ORDEN_TIMEOUT` = 30s; orden de fábrica `searxng` hasta la Tarea 7.

## Review Focus

- Un resultado sin motores (`engines` vacío): el puntaje no cambia y no divide por cero.
- El modelo contesta con texto alrededor, números repetidos, fuera de rango o en formato "1. 2. 3.": se toma lo válido, sin repetir.
- Menos de 20 resultados (por ejemplo 5): el modelo ve sólo esos, y los números válidos son 1..5.
- `orden=modelo` en la página 2: no llama al modelo y `meta.orden` es `familias`.
- La memoria recibe los puestos de SearXNG aunque se reordene (el reordenamiento no muta el slice que va a la memoria).

---

### Task 1: Familias y orden por familia

**Files:**
- Create: `internal/search/orden.go`
- Test: `internal/search/orden_test.go`
- Modify: `internal/search/service.go` (campo `Familias`, `FromEnv`, doc de variables)

**Interfaces:**
- Produces:
  - `const DefaultFamilias = "google:google,startpage;bing:bing,duckduckgo,yahoo;brave:brave,braveapi"`
  - `func ParseFamilias(s, def string) map[string]string` — motor (minúsculas) → familia. Mismo formato y reglas que `ParseLanguageEngines` (vacío = def, `-` = mapa vacío).
  - `func familiaDe(motor string, fam map[string]string) string` — busca el miembro más largo `m` con `motor == m`, o prefijo `m+" "`, o prefijo `m+"."`; si no hay, devuelve el propio motor.
  - `func porFamilias(rs []searx.Result, fam map[string]string) []searx.Result` — devuelve un slice NUEVO: puntaje = puntaje × familias distintas ÷ motores (sin motores, igual), orden estable por puntaje descendente, `Rank` renumerado desde 1. No modifica `rs`.
  - Campo `Service.Familias map[string]string`, cargado en `FromEnv` con `ParseFamilias(os.Getenv("SEARCHGIRL_FAMILIAS"), DefaultFamilias)`.

- [ ] **Step 1: Write the failing tests** en `orden_test.go`:
  - `TestParseFamilias`: el de fábrica da `fam["duckduckgo"]=="bing"`, `fam["braveapi"]=="brave"`; `"-"` da mapa vacío; `"A:X, y ;b:"` da `{"x":"a","y":"a"}` (sin el grupo vacío).
  - `TestFamiliaDeCubreVariantes`: con el de fábrica, `google cse images`→`google`, `duckduckgo web`→`bing`, `bing news`→`bing`, `brave.news`→`brave`, `braveapi`→`brave`, `mojeek`→`mojeek`, `googlex`→`googlex`.
  - `TestPorFamiliasUnaFamiliaCuentaUnaVez`: A (score 3, engines bing,duckduckgo,yahoo) y B (score 2, engines google cse,mojeek) → B primero con score 2, A con score 1; ranks 1 y 2.
  - `TestPorFamiliasSinMotoresNoCambia`: un resultado con engines vacío y score 5 queda en 5.
  - `TestPorFamiliasNoTocaElOriginal`: después de llamar, el slice de entrada conserva orden, scores y ranks.

- [ ] **Step 2: Run to verify they fail**
  Run: `go test ./internal/search/ -run 'Familia' -count=1`
  Expected: FAIL de compilación (`undefined: ParseFamilias`).

- [ ] **Step 3: Implement** lo de Interfaces en `orden.go` y el campo + `FromEnv` + línea `SEARCHGIRL_FAMILIAS` en el comentario de variables de `FromEnv`. Reusar `ParseEngineList` y `lowerAll`.

- [ ] **Step 4: Run to verify they pass**
  Run: `go test ./internal/search/ -count=1`
  Expected: PASS.

- [ ] **Step 5: Commit** `feat(search): familias de índice y orden por familia`.

### Task 2: Parámetro `orden` (searxng y familias) en servicio, API y MCP

**Files:**
- Modify: `internal/searx/normalize.go` (`Meta`), `internal/search/service.go`, `internal/api/api.go`, `internal/mcpsrv/server.go`
- Test: `internal/search/orden_test.go`, `internal/api/api_test.go`, MCP en su test existente si lo hay (si no, en `internal/mcpsrv/server_test.go` nuevo)

**Interfaces:**
- Consumes: `porFamilias`, `Service.Familias` (Task 1).
- Produces:
  - `searx.Meta` suma `Orden string \`json:"orden,omitempty"\`` y `AvisoOrden string \`json:"aviso_orden,omitempty"\``.
  - `Query.Orden string`; `Service.OrdenDefault string` (vacío = `"searxng"`).
  - Valores válidos: `searxng`, `familias`, `modelo` (en minúsculas; se aceptan mayúsculas y se pasan a minúsculas). Otro valor: error `unknown orden "x" (valid: searxng, familias, modelo)`; `isBadRequest` lo reconoce (marcador `unknown orden`).
  - La clave de caché suma el orden efectivo.
  - Dentro de la función de la caché, después de `searchSplit` y de `Memoria.Guardar`: con `familias` (y por ahora `modelo`, que la Task 3 completa) `resp.Results = porFamilias(resp.Results, s.Familias)`. `resp.Meta.Orden` = el orden aplicado.
  - API: parámetro `orden`. MCP: `searchIn.Orden string \`json:"orden,omitempty" jsonschema:"result order: searxng, familias (one vote per index family) or modelo (the local model reorders the top 20; slower); default is the instance default"\``.

- [ ] **Step 1: Write the failing tests**
  - `TestOrdenFamiliasReordena` (search): servidor falso con A (score 3, bing,duckduckgo,yahoo) antes que B (score 2, google cse,mojeek). Con `Orden:"familias"` B queda primero y `Meta.Orden=="familias"`; sin `Orden`, A primero y `Meta.Orden=="searxng"`.
  - `TestOrdenDesconocidoEsError` (search): `Orden:"azar"` da error que contiene `unknown orden`.
  - `TestOrdenVaEnLaClaveDeCache` (search): misma búsqueda con `searxng` y con `familias` → 2 pedidos al servidor falso; repetir `familias` → sigue en 2.
  - `TestOrdenNoCambiaLoQueVaALaMemoria` (search): con una `Memoria` falsa que copia lo recibido, `Orden:"familias"` y el caso A/B: la memoria recibe A con rank 1.
  - `TestSearchOrdenDesconocido400` (api): `GET /api/search?q=x&orden=azar` → 400.
  - MCP: la llamada a `search` con `orden:"familias"` llega al servicio (`Meta.Orden=="familias"` en el contenido estructurado).

- [ ] **Step 2: Run to verify they fail**
  Run: `go test ./internal/search/ ./internal/api/ ./internal/mcpsrv/ -count=1`
  Expected: FAIL (compilación: `q.Orden undefined` / `Meta.Orden undefined`).

- [ ] **Step 3: Implement** lo de Interfaces.

- [ ] **Step 4: Run to verify they pass**
  Run: `go test ./... -count=1`
  Expected: PASS (los memoria tests pueden saltear sin Postgres).

- [ ] **Step 5: Commit** `feat: parámetro orden (searxng, familias) en la API y el MCP`.

### Task 3: Reordenamiento con el modelo

**Files:**
- Modify: `internal/search/orden.go`, `internal/search/service.go`, `cmd/searchgirl/serve.go`, `README.md` (fila de variables)
- Test: `internal/search/orden_test.go`

**Interfaces:**
- Consumes: Task 2.
- Produces:
  - `type Modelo interface { Available() bool; Complete(ctx context.Context, prompt string) (string, error) }` en `search`; `*llm.Store` lo cumple. Campo `Service.Modelo Modelo`; `serve.go` asigna `svc.Modelo = store`.
  - `Service.OrdenTimeout time.Duration` (`FromEnv`: `envDuration("SEARCHGIRL_ORDEN_TIMEOUT", 30*time.Second)`; 0 = sin límite).
  - `func promptOrden(consulta string, rs []searx.Result) string` — la consulta y los resultados numerados desde 1 (título, dominio, resumen recortado a 200 runas); pide sólo los números separados por coma, del más útil al menos útil.
  - `func leerOrden(respuesta string, n int) []int` — números de la respuesta en orden de aparición, dentro de 1..n, sin repetir.
  - `func (s *Service) porModelo(ctx context.Context, consulta string, rs []searx.Result) ([]searx.Result, string)` — toma los primeros 20, devuelve un slice NUEVO (los elegidos en el orden del modelo, después los no nombrados de esos 20 en su orden, después el resto) con `Rank` renumerado, y un aviso vacío si anduvo. Avisos: `sin modelo configurado`, `el modelo tardó más de <timeout>`, `el modelo falló`, `respuesta del modelo ilegible`. Con aviso, devuelve `rs` tal cual.
  - En `Search`: `modelo` en la página 1 aplica `porFamilias` y después `porModelo`; con aviso, `Meta.Orden="familias"` y `Meta.AvisoOrden=aviso`; sin aviso, `Meta.Orden="modelo"`. En página 2 o más, `modelo` = `familias` sin llamar al modelo.
  - La caché no guarda respuestas con `Meta.AvisoOrden != ""` (se suma a `vacia` en el `skip` de `DoUnless`).

- [ ] **Step 1: Write the failing tests** con un `Modelo` falso (respuesta, error y demora configurables, cuenta llamadas):
  - `TestLeerOrden`: `"3, 1, 3, 9, 2"` con n=3 → `[3 1 2]`; `"1. foo\n2. bar"` con n=2 → `[1 2]`; `"ninguno"` → vacío.
  - `TestOrdenModeloReordena`: 3 resultados, el modelo contesta `"3,1"` → orden 3,1,2, ranks 1..3, `Meta.Orden=="modelo"`.
  - `TestOrdenModeloSoloLosPrimeros20`: 25 resultados, el modelo contesta `"20"` → el 20 primero, el 21 sigue en el puesto 21; el prompt no menciona el título del 21.
  - `TestOrdenModeloIlegibleCaeAFamilias`: respuesta `"no sé"` → orden por familias, `Meta.Orden=="familias"`, aviso `respuesta del modelo ilegible`; repetir la búsqueda vuelve a llamar al modelo (no quedó en caché).
  - `TestOrdenModeloLento`: demora 200ms con `OrdenTimeout` 50ms → aviso que contiene `tardó`.
  - `TestOrdenModeloSinModelo`: `Modelo` nil → aviso `sin modelo configurado`, resultados presentes.
  - `TestOrdenModeloPagina2NoLlama`: `Page: 2` → 0 llamadas al modelo, `Meta.Orden=="familias"`.

- [ ] **Step 2: Run to verify they fail**
  Run: `go test ./internal/search/ -run 'Orden' -count=1`
  Expected: FAIL de compilación (`undefined: leerOrden` / `s.Modelo undefined`).

- [ ] **Step 3: Implement** lo de Interfaces; README: filas `SEARCHGIRL_FAMILIAS` y `SEARCHGIRL_ORDEN_TIMEOUT`, y el parámetro `orden` en la sección de la API con la advertencia de que con Claude configurado cada reordenamiento se paga.

- [ ] **Step 4: Run to verify they pass**
  Run: `go vet ./... && go test ./... -count=1`
  Expected: PASS.

- [ ] **Step 5: Commit** `feat(search): el modelo reordena los primeros 20 con orden=modelo`.

### Task 4: El banco mide el orden

**Files:**
- Modify: `internal/eval/cliente.go`, `internal/eval/medir.go`, `cmd/searchgirl/eval.go`, `eval/README.md`
- Test: `internal/eval/cliente_test.go`, `internal/eval/medir_test.go`, `cmd/searchgirl/eval_test.go`

**Interfaces:**
- Produces:
  - `Opciones.Orden string`: si no está vacío, `Buscar` manda `orden=<valor>`.
  - `ResultadoCaso.Ms int64 \`json:"ms,omitempty"\``: lo que tardó la búsqueda medido en el banco (desde el pedido hasta la respuesta, sin la pausa).
  - `Resumen.MsPromedio int64` y `Resumen.MsMax int64` (json `ms_promedio`, `ms_max`), sobre los casos sin error.
  - `-orden` en `eval` (valores `searxng|familias|modelo`; otro valor: uso y código 2); el reporte suma `Orden string \`json:"orden,omitempty"\``; el resumen en pantalla suma `· tiempo promedio Xs · máximo Ys`.

- [ ] **Step 1: Write the failing tests**
  - `TestBuscarMandaOrden` (cliente): servidor falso registra la query; con `Opciones{Orden:"modelo"}` llega `orden=modelo`; sin Orden no llega el parámetro.
  - `TestResumirTiempos` (medir): casos con Ms 100, 300 y uno con error → promedio 200, máximo 300.
  - `TestEvalOrdenInvalido` (cmd): `-orden azar` → código 2 y el uso en stderr.
  - `TestEvalReporteAnotaOrden` (cmd): con `-orden familias` contra un servidor falso, el JSON del reporte tiene `"orden": "familias"`.

- [ ] **Step 2: Run to verify they fail**
  Run: `go test ./internal/eval/ ./cmd/searchgirl/ -count=1`
  Expected: FAIL de compilación.

- [ ] **Step 3: Implement** lo de Interfaces y documentar `-orden` en `eval/README.md`.

- [ ] **Step 4: Run to verify they pass**
  Run: `go vet ./... && go test ./... -count=1`
  Expected: PASS.

- [ ] **Step 5: Commit** `feat(eval): el banco mide los órdenes`.

### Task 5: Publicar 0.9.0 y deployar

**Files:** `cmd/searchgirl/main.go` (`const version = "0.9.0"`), `CHANGELOG.md` (sección 0.9.0), `DEPLOY.md` (variables nuevas).

- [ ] **Step 1:** Versión, CHANGELOG y DEPLOY. `go test ./cmd/... -count=1` → PASS (el test de versión vs CHANGELOG).
- [ ] **Step 2:** Commit `chore: 0.9.0 — orden por familia y por modelo`, push a main, esperar CI (`test` e `image` en success) y la Release `v0.9.0`.
- [ ] **Step 3:** Deploy de `searchgirl` en EasyPanel (`deployAppService`, proyecto `escriba`). Verificar en los registros `SEARCHGIRL v0.9.0` y que `/api/search?q=x&orden=familias` responda con `meta.orden = familias`.

### Task 6: Casos `enterrado`

**Files:** `eval/banco.json`, `internal/eval/banco_test.go` (si hace falta que acepte el tipo nuevo), docs del banco.

- [ ] **Step 1:** Escribir ~30 candidatos de tipo `enterrado` en un archivo aparte del scratchpad (formato del banco), variados: sitios oficiales tapados por noticias, documentación tapada por foros, datos puntuales, productos.
- [ ] **Step 2:** Correrlos contra producción con `-orden searxng` y quedarse con los que dan puesto entre 4 y 20 (~15). Si quedan menos de 10, escribir más candidatos y repetir.
- [ ] **Step 3:** Sumarlos a `eval/banco.json`; `go test ./internal/eval/ -count=1` → PASS. Actualizar la cantidad de casos en README/DEPLOY/eval README. Commit `feat(eval): casos enterrados para medir el orden`.

### Task 7: Medir y decidir

- [ ] **Step 1:** Correr el banco completo tres veces contra producción: `-orden searxng -etiqueta orden-searxng`, `-orden familias -etiqueta orden-familias`, `-orden modelo -etiqueta orden-modelo`.
- [ ] **Step 2:** Comparar según la spec ("Cómo se decide"): los 56 de siempre (top 3 y MRR, sin empeorar) y los `enterrado` (MRR). Anotar los tiempos del modelo.
- [ ] **Step 3:** Si `familias` gana: test que falle (`TestOrdenDeFabricaEsFamilias`: sin `Orden` y sin `OrdenDefault`, `Meta.Orden=="familias"`), cambiar el de fábrica, suite verde, versión 0.9.1 + CHANGELOG, commit, push, CI, deploy. Si no gana, queda `searxng` y el CHANGELOG/README lo dicen.
- [ ] **Step 4:** README: qué orden conviene y cuánto tarda el modelo, con los números medidos.
- [ ] **Step 5:** Probar la página: una búsqueda tarda lo de siempre y muestra resultados (la página no manda `orden`).
