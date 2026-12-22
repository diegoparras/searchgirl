# Buscar en el mundo — plan de implementación

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Con `mundo`, Searchgirl traduce la búsqueda a otros idiomas, consulta los motores de cada idioma, traduce de vuelta y mezcla los resultados marcando el idioma.

**Architecture:** La búsqueda de siempre pasa a `buscarBase`; `Search` le suma, si se pide, un paso `buscarMundo` que usa `buscarBase` por idioma (con caché, ritmo, memoria y log) y el `Modelo` de la etapa 3 para traducir. La página hace un segundo pedido con `solo_mundo=1` y mezcla al tocar un aviso.

**Tech Stack:** Go 1.26, sin dependencias nuevas; página en JS plano (`internal/web/assets`).

**Spec:** `docs/superpowers/specs/2026-12-22-searchgirl-mundo-design.md`

## Global Constraints

- Nunca guardar quién buscó: la memoria no recibe cliente, IP ni hora (regla del camión).
- Las búsquedas de cada idioma pasan por `Ritmo.Esperar`; no se saltea.
- Las búsquedas de afuera no usan motores privados (sin `Tokens`).
- Sin `mundo`, la búsqueda se comporta exactamente como hoy.
- Textos de la página en castellano rioplatense; la UI sigue la skill `escriba-design-system`.
- Comandos de test: `bash .superpowers/gt.sh "<cmd>"` (Go en docker vía WSL).
- Commits con `git commit -F archivo` y la línea `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- La versión de `cmd/searchgirl/main.go` tiene que coincidir con la primera del CHANGELOG.

## Review Focus

- El modelo contesta con texto de más ("Aquí está la traducción:", comillas, `**zh**:`): los lectores tienen que ignorarlo y no inventar traducciones.
- Una marca de dos palabras ("Jazmín Chebar") que el modelo traduce o pierde: se repone.
- El ritmo dice "ocupado" a mitad del mundo: ese idioma se saltea con aviso y la base vuelve igual.
- La misma dirección en la base y en un idioma, o en dos idiomas: aparece una sola vez.
- Un idioma pedido igual al de la búsqueda (`language=en` con `en` en la lista): se saltea.

## Pre-flight: hallazgo del plan sobre la spec

El servidor tiene `WriteTimeout: 120s` (`cmd/searchgirl/serve.go`) y el banco corta a los 90 s.
La spec dice 2 minutos para el mundo: una respuesta que llegue al tope se cortaría. **El
tiempo de fábrica del mundo es 90 s** y el cliente del banco pasa a 150 s.

---

### Task 1: Idiomas y traducción de la búsqueda

**Files:**
- Create: `internal/search/idiomas.go`, `internal/search/traducir.go`, `internal/search/traducir_test.go`

**Interfaces:**
- Produces:
  - `type Idioma struct{ Codigo, Nombre, SearX string }` y `var IdiomasMundo []Idioma` con: en inglés en, zh chino zh-CN, ru ruso ru, ko coreano ko, ja japonés ja, cs checo cs, de alemán de, fr francés fr, pt portugués pt, it italiano it.
  - `const DefaultMundoIdiomas = "en,zh,ru,ko"`
  - `func NombreIdioma(codigo string) string` ("" si no existe)
  - `func ParseMundo(valor string, fabrica []string) ([]Idioma, error)`: "" → nil; "1" → la lista de fábrica; si no, códigos separados por coma (minúsculas, sin espacios, sin repetir, en el orden pedido). Desconocido → error que contiene `unknown mundo language "xx"`.
  - `func protegidas(consulta string) []string`: lo que va entre comillas dobles, las secuencias de 2 o más palabras seguidas que empiezan con mayúscula, y las palabras sueltas con mayúscula que no son la primera.
  - `func reponer(traduccion string, prot []string) string`: agrega al final cada protegida que no esté (sin distinguir mayúsculas).
  - `func promptTraducirBusqueda(consulta string, idiomas []Idioma) string`
  - `func leerTraducciones(respuesta string, idiomas []Idioma) map[string]string`: líneas `código: texto`; tolera viñetas, `**`, comillas alrededor del texto y líneas de más; ignora códigos que no se pidieron y textos vacíos.

- [ ] **Step 1: tests que fallan** en `traducir_test.go`:
  - `TestParseMundo`: `""`→nil; `"1"` con fábrica `[en zh]` → códigos `[en zh]`; `" ZH, en ,zh"` → `[zh en]`; `"xx"` → error con `unknown mundo language "xx"`.
  - `TestProtegidas`: `"cartera Jazmín Chebar negra"` → `["Jazmín Chebar"]`; `"Jazmín Chebar camperas"` → `["Jazmín Chebar"]`; `"Cartera de cuero"` → vacío; `"zapatillas \"topper\" blancas"` → `["topper"]`; `"botas de Prüne"` → `["Prüne"]`.
  - `TestReponer`: `reponer("铆钉包", ["Jazmín Chebar"])` == `"铆钉包 Jazmín Chebar"`; si ya está (`"jazmín chebar 包"`) no cambia.
  - `TestLeerTraducciones`: respuesta `"Aquí van:\n- **zh**: \"铆钉真皮包\"\nru: кожаная сумка\nxx: nada\nko:\n"` con idiomas zh, ru, ko → `{zh: 铆钉真皮包, ru: кожаная сумка}`.
  - `TestPromptTraducirBusquedaNombraIdiomas`: el pedido contiene la consulta, `zh` y `chino`, y la frase de no traducir marcas ni nombres propios.
- [ ] **Step 2:** `bash .superpowers/gt.sh "go test ./internal/search/ -run 'Mundo|Protegidas|Reponer|Traducciones|TraducirBusqueda' -count=1"` → FAIL (no compila).
- [ ] **Step 3:** implementar.
- [ ] **Step 4:** mismo comando → PASS; `go vet ./...` limpio.
- [ ] **Step 5:** commit `feat(search): idiomas del mundo y traducción de la búsqueda`.

### Task 2: Traducción de resultados

**Files:** Modify `internal/search/traducir.go`, `internal/search/traducir_test.go`, `internal/searx/normalize.go` (+ su test si hace falta).

**Interfaces:**
- Produces:
  - En `searx.Result`: `Idioma string json:"idioma,omitempty"`, `TituloOriginal string json:"titulo_original,omitempty"`, `ResumenOriginal string json:"resumen_original,omitempty"`.
  - En `searx.Meta`: `Mundo []string json:"mundo,omitempty"`, `AvisoMundo string json:"aviso_mundo,omitempty"`; `Clone` copia `Meta.Mundo`.
  - `func promptTraducirResultados(rs []searx.Result, idioma Idioma) string`: una línea por resultado, `N. título ||| resumen` (resumen recortado a 200 runas con `recortar`), pidiendo la misma forma de vuelta en castellano.
  - `func leerResultadosTraducidos(respuesta string, n int) map[int][2]string`: lee `N. título ||| resumen` (tolera `N)` y espacios); sin `|||` toma todo como título y resumen vacío; ignora N fuera de 1..n.

- [ ] **Step 1: tests que fallan:**
  - `TestLeerResultadosTraducidos`: `"Listo:\n1. Bolso de cuero ||| Hecho a mano\n2) Cartera con tachas\n7. fuera ||| x"` con n=2 → `{1: [Bolso de cuero, Hecho a mano], 2: [Cartera con tachas, ""]}`.
  - `TestPromptTraducirResultadosRecorta`: un resumen de 300 runas aparece recortado; el pedido nombra el idioma (`chino`).
  - `TestCloneCopiaMundo` (en `internal/searx`): cambiar `Meta.Mundo[0]` del clon no cambia el original.
- [ ] **Step 2:** `go test ./internal/search/ ./internal/searx/ -count=1` → FAIL.
- [ ] **Step 3:** implementar.
- [ ] **Step 4:** → PASS.
- [ ] **Step 5:** commit `feat(search): traducción de resultados`.

### Task 3: El mundo en el servicio

**Files:** Modify `internal/search/service.go`; Create `internal/search/mundo.go`, `internal/search/mundo_test.go`.

**Interfaces:**
- Consumes: Task 1 y 2; `Modelo` y `recortar` de la etapa 3; `cache.New(ttl, max)`.
- Produces:
  - `Query`: `Mundo string` (crudo, como llega), `MundoOriginal bool`, `SoloMundo bool`, y el campo interno `sinPrivados bool` (no manda `Tokens`).
  - `Service`: `MundoIdiomas []string` (de `SEARCHGIRL_MUNDO_IDIOMAS`, fábrica `DefaultMundoIdiomas`, parseado con `ParseEngineList`), `MundoTimeout time.Duration` (`SEARCHGIRL_MUNDO_TIMEOUT`, fábrica 90 s), `Traducciones *cache.Cache` (nil = sin caché; `FromEnv` usa 24 h y 5000 entradas). Documentar las dos variables en el comentario de `FromEnv`.
  - Errores: `unknown mundo language ...` (de `ParseMundo`), `solo_mundo needs mundo`.
  - `func (s *Service) buscarBase(ctx context.Context, q Query, orden string) (*searx.Response, error)`: el cuerpo actual de `Search` desde `params` hasta el `Clone` (sin cambios de conducta).
  - `func (s *Service) buscarMundo(ctx context.Context, q Query, idiomas []Idioma, base *searx.Response) *searx.Response`
  - `func mezclar(base, afuera []searx.Result) []searx.Result`: sin repetir URL (gana la base; entre idiomas, el primero), orden estable por `Score` descendente, `Rank` renumerado.

**Cómo es `Search` después:** valida como hoy, más `ParseMundo(q.Mundo, s.MundoIdiomas)` y `SoloMundo` sin mundo → error. Sin idiomas → `buscarBase`. Con página > 1 → `buscarBase` con `Meta.AvisoMundo = "buscar en el mundo es sólo para la primera página"`. Si no, base (salvo `SoloMundo`: respuesta vacía con `Results: []`) y después `buscarMundo`.

**`buscarMundo`:**
1. Saca de la lista el idioma de la búsqueda (comparando el código con el prefijo de `q.Language`).
2. Sin `Modelo` disponible → aviso `sin modelo configurado`, devuelve la base.
3. Contexto con `MundoTimeout`. Traduce la búsqueda en un pedido (caché `Traducciones`, clave `q|<consulta en minúsculas>|<códigos>`), aplica `reponer(…, protegidas(q.Query))`. Un idioma sin traducción → aviso `<nombre>: no se pudo traducir la búsqueda`.
4. Por idioma, en orden: `buscarBase(ctx, Query{Query: trad, Category, Language: idioma.SearX, TimeRange, SafeSearch, Page: 1, NoGuardar: q.NoGuardar, sinPrivados: true}, "searxng")`. `ErrOcupado` → aviso `<nombre>: el ritmo estaba ocupado`; otro error → `<nombre>: falló la búsqueda`; plazo vencido → aviso `el mundo tardó más de <MundoTimeout>` y corta. Toma los primeros 20, marca `Idioma`.
5. Salvo `MundoOriginal`: traduce cada idioma en un pedido (caché por `r|<código>|<url>|<título>`; sólo se piden los que faltan). Con traducción: `TituloOriginal`/`ResumenOriginal` = lo original, `Title`/`Snippet` = castellano. Sin traducción para un resultado: queda en su idioma. Si el pedido entero falla: aviso `<nombre>: no se pudieron traducir los resultados`.
6. `mezclar`; `Meta.Mundo` = códigos consultados; `Meta.AvisoMundo` = avisos unidos con `; `; `Meta.Total` suma los de afuera agregados; `Meta.TookMs` = tiempo total.

- [ ] **Step 1: tests que fallan** en `mundo_test.go`, con un SearXNG falso que responde según `language` (un resultado por idioma con URL propia, y en `es` además una URL repetida en `zh`) y el `modeloFalso` de `orden_test.go` (que pase a contestar según el pedido: si el prompt pide traducir la búsqueda, `zh: 铆钉包\nen: studded bag`; si pide resultados, `1. Título traducido ||| Resumen traducido`):
  - `TestMundoMezclaYMarca`: `Mundo: "zh,en"` → hay resultados con `Idioma` zh y en, con `Title` traducido y `TituloOriginal` lleno; `Meta.Mundo == [zh en]`; la URL repetida aparece una sola vez y sin `Idioma`.
  - `TestMundoOriginalNoTraduceResultados`: con `MundoOriginal` el modelo recibe un solo pedido (el de la búsqueda) y los títulos quedan en su idioma.
  - `TestSoloMundoSinBase`: `SoloMundo` → ningún pedido a SearXNG con `language=es`; sólo resultados con `Idioma`.
  - `TestSoloMundoSinMundoEsError` y `TestMundoIdiomaDesconocidoEsError`.
  - `TestMundoSinModelo`: sin `Modelo` → la base intacta y `AvisoMundo == "sin modelo configurado"`.
  - `TestMundoSalteaElIdiomaDeLaBusqueda`: `Language: "en"`, `Mundo: "en,zh"` → sólo se busca zh.
  - `TestMundoRitmoOcupado`: con un `Ritmo` cuyo `EsperaMax` hace que el segundo idioma dé `ErrOcupado` → la base y el primer idioma vuelven, aviso con `ritmo estaba ocupado`.
  - `TestMundoSinPrivados`: con `EngineTokens` para el cliente, el pedido de la base lleva el token y los de afuera no.
  - `TestMundoReponeLaMarca`: el modelo traduce `"cartera Jazmín Chebar"` a `zh: 包` → el pedido a SearXNG en zh lleva `Jazmín Chebar`.
  - `TestMundoUsaLaCacheDeTraducciones`: dos búsquedas iguales → el modelo recibe los pedidos una sola vez.
  - `TestMundoPagina2Avisa`: `Page: 2` → sin pedidos al modelo y con aviso.
  - `TestMundoGuardaLaBusquedaTraducida`: con `Memoria` (`memoriaFunc` extendida o una falsa que anote consulta e idioma) se guarda la búsqueda en zh con su texto traducido y `zh-CN`; con `NoGuardar` no se guarda ninguna.
  - `TestSinMundoNoCambia`: sin `Mundo` la respuesta es igual a la de hoy (`Meta.Mundo` vacío, sin pedidos al modelo).
- [ ] **Step 2:** `go test ./internal/search/ -count=1` → FAIL.
- [ ] **Step 3:** implementar (mover el cuerpo a `buscarBase` primero, correr la suite, después agregar el mundo).
- [ ] **Step 4:** `go vet ./... && go test ./... -count=1` → PASS.
- [ ] **Step 5:** commit `feat(search): buscar en el mundo`.

### Task 4: API, MCP y configuración

**Files:** Modify `internal/api/api.go`, `internal/api/api_test.go`, `internal/mcpsrv/server.go`, `internal/mcpsrv/server_test.go`, `cmd/searchgirl/serve.go`, `cmd/searchgirl/eval.go` (sólo el timeout del cliente: 150 s).

**Interfaces:**
- API: `mundo`, `mundo_original=1`, `solo_mundo=1` → `Query`; `isBadRequest` suma `unknown mundo language` y `solo_mundo needs mundo`.
- `/api/config` suma `"mundo": {"idiomas": <MundoIdiomas>, "nombres": {<código>: <nombre>} de IdiomasMundo}`.
- MCP `searchIn`: `Mundo string json:"mundo,omitempty"` (jsonschema: "search other languages too: comma-separated codes (en, zh, ru, ko, ja, cs, de, fr, pt, it) or 1 for the instance default; slower, page 1 only"), `MundoOriginal bool json:"mundo_original,omitempty"` (jsonschema: "with mundo: return foreign results untranslated (faster)"). En el texto: cada resultado de afuera lleva ` [<nombre>]` después del título; si hay `AvisoMundo`, una línea `(world search notice: …)`.
- `serve.go`: nada nuevo si `Modelo` ya está conectado (verificarlo).

- [ ] **Step 1: tests que fallan:** `TestSearchMundoDesconocido400`, `TestSearchSoloMundoSinMundo400`, `TestConfigTraeIdiomasDelMundo` (api); en `TestMCPServer`, `mundo: "zh"` sin modelo → no es error y el texto dice `sin modelo configurado`.
- [ ] **Step 2:** `go test ./internal/api/ ./internal/mcpsrv/ -count=1` → FAIL.
- [ ] **Step 3:** implementar.
- [ ] **Step 4:** `go vet ./... && go test ./... -count=1` → PASS.
- [ ] **Step 5:** commit `feat: parámetro mundo en la API y el MCP`.

### Task 5: La página

**Files:** Modify `internal/web/assets/app.js`, `internal/web/assets/app.css`, `internal/web/assets/index.html`.

Antes de tocar la UI, cargar la skill `escriba-design-system`.

- Casillas de idiomas al lado del buscador de resultados, sólo en General, con nombres y lista de fábrica de `config.mundo`; la elección se guarda en `localStorage` (`searchgirl.mundo`). Ninguna marcada = sin segundo pedido.
- En `runSearch` (no en "más resultados"), después del pedido normal y sólo en General página 1: `fetch("/api/search?…&mundo=<códigos>&solo_mundo=1")`. Un número de búsqueda descarta respuestas viejas si se buscó otra cosa.
- Cuando llega con resultados: aviso arriba de la lista "Llegaron N resultados de afuera · tocá para sumarlos". Al tocarlo: se descartan los que ya están (misma URL), se mezcla por `score`, se vuelve a dibujar la lista y el aviso desaparece.
- `itemOf`: si `res.idioma`, etiqueta con el nombre del idioma junto al título y, si hay `titulo_original`, una línea gris con el original.
- `renderFoot`: si llegó `aviso_mundo`, se suma "· mundo: <aviso>".

- [ ] **Step 1:** levantar local: SearXNG del `docker-compose.yml`, Searchgirl con `go run ./cmd/searchgirl` en modo abierto (127.0.0.1) y un modelo falso compatible con OpenAI escrito en el scratchpad (Python, contesta traducciones fijas) en `LLM_BASE_URL`.
- [ ] **Step 2:** en el navegador interno, buscar "cartera de cuero con tachas" con chino e inglés marcados: aparecen los resultados normales, después el aviso; al tocarlo se intercalan con etiqueta y título original; la lista no se mueve antes de tocar; otra búsqueda antes de que llegue no muestra el aviso viejo; sin casillas no hay segundo pedido (verlo en los pedidos de red).
- [ ] **Step 3:** captura de pantalla para Diego.
- [ ] **Step 4:** commit `feat(web): resultados de afuera en la página`.

### Task 6: El banco mide el mundo

**Files:** Modify `internal/eval/cliente.go`, `internal/eval/cliente_test.go`, `cmd/searchgirl/eval.go`, `cmd/searchgirl/eval_test.go`, `eval/README.md`.

**Interfaces:** `Opciones.Mundo string` → `mundo` en el pedido; flag `-mundo` (válido: `1` o códigos de 2 letras separados por coma; si no, uso + exit 2); `reporte.Mundo string json:"mundo,omitempty"`.

- [ ] **Step 1: tests que fallan:** `TestBuscarMandaMundo` (con `Mundo` lo manda; sin `Mundo` no), `TestRunEvalMundoInvalido` (`-mundo chino` → exit 2, ninguna búsqueda), `TestRunEvalReporteAnotaMundo`.
- [ ] **Step 2:** `go test ./internal/eval/ ./cmd/searchgirl/ -count=1` → FAIL.
- [ ] **Step 3:** implementar; README del banco: cómo medir el mundo.
- [ ] **Step 4:** → PASS.
- [ ] **Step 5:** commit `feat(eval): el banco mide el mundo`.

### Task 7: Publicar la 0.10.0

**Files:** `cmd/searchgirl/main.go`, `CHANGELOG.md`, `README.md` (parámetros `mundo`, `mundo_original`, `solo_mundo`; variables `SEARCHGIRL_MUNDO_IDIOMAS` y `SEARCHGIRL_MUNDO_TIMEOUT`; cómo proteger una marca de una palabra con comillas), `DEPLOY.md` (nada que configurar; usa el modelo de la Respuesta IA; con Claude se paga).

- [ ] **Step 1:** versión 0.10.0 y textos; `go test ./cmd/... -count=1` → PASS.
- [ ] **Step 2:** commit, push, CI verde, Release v0.10.0.
- [ ] **Step 3:** deploy `searchgirl` en EasyPanel; los registros dicen `SEARCHGIRL v0.10.0`.
- [ ] **Step 4:** en producción, `mundo=zh,en` con "cartera de cuero con tachas": vuelven resultados con `idioma`, traducidos, y el tiempo; sin `mundo`, igual que antes.

### Task 8: Medir y decidir

- [ ] **Step 1:** con WSL despierto (`wsl -d Ubuntu -- sleep infinity` en segundo plano), correr el banco completo contra producción sin mundo (`-etiqueta mundo-no`) y con `-mundo 1` (`-etiqueta mundo-si`).
- [ ] **Step 2:** comparar como dice la spec: tipo `mundo` (top 10) mejora y los 56 de siempre no empeoran (top 3 y MRR). Anotar tiempos.
- [ ] **Step 3:** si los 56 empeoran: test que falle (`TestMundoDespuesDeLos10DeBase`: con base de 12 y uno de afuera con puntaje más alto, el de afuera queda en el puesto 11), cambiar `mezclar` para la API, suite verde, 0.10.1, publicar y desplegar. La página no cambia.
- [ ] **Step 4:** revisar a mano 20 títulos traducidos por idioma (de los reportes) y anotar cuántos se entienden; si un idioma queda flojo, anotarlo como propuesta de modelo pago para ese idioma (no se implementa sin el sí de Diego).
- [ ] **Step 5:** README: números medidos y la conclusión; commit y push.
