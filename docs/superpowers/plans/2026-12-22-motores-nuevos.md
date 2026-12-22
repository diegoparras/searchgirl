# Motores nuevos (etapa 2 del camión) — plan de implementación

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Que Searchgirl deje de depender de Yahoo: probar uno por uno los motores nuevos (puertas a Google, chinos, ruso, coreano, checo e independientes), sumar los que traen buenos resultados y medir con el banco que la calidad no empeora.

**Architecture:** Tres piezas de código y una fase de operación. (1) La API acepta `solo_motores=1`: con `engines`, consulta sólo esos motores, sin sumar los de la categoría; así un motor apagado se prueba sin tocar las búsquedas de los demás clientes. (2) El banco sabe probar: `-motores`, `-solo` y `-tipos`, siempre con `memoria=no`, y suma casos escritos en chino, ruso, coreano y checo. (3) Los motores de otro idioma sólo entran cuando la búsqueda está en su idioma (`SEARCHGIRL_MOTORES_IDIOMA`), vía `disabled_engines`, que ya existe en el cliente de SearXNG. (4) Operación: Diego pega en el File Mount de SearXNG un bloque con los candidatos cargados pero apagados (cada uno directo y por WARP), el banco los prueba, y con lo que sirve se arma la configuración final.

**Tech Stack:** Go 1.26, SearXNG 2026.12 (imagen `searxng/searxng:latest`), YAML del File Mount de EasyPanel.

**Spec:** `docs/superpowers/specs/2026-12-22-searchgirl-camion-design.md` (etapa 2).

## Hechos verificados (imagen SearXNG 2026.12.22)

- Existen como motores: `startpage`, `gmx`, `tonline`, `baidu`, `sogou`, `360search`, `quark`, `yandex`, `naver`, `seznam`, `mojeek`, `mwmbl`, `yacy`, `wiby`, `yep`, `brave` (el buscador de Brave sin API, índice propio y gratis) y `marginalia`.
- De fábrica: `startpage`, `tonline`, `mojeek` y `marginalia` vienen `inactive: true` (no se cargan); los demás, `disabled: true` (se cargan, pero no entran en las búsquedas de su categoría).
- `searx/webadapter.py` (`parse_generic`): con el parámetro `engines`, SearXNG usa cualquier motor cargado aunque esté `disabled`; si además va `categories`, suma todos los motores de la categoría. Searchgirl hoy siempre manda `categories` (por defecto `general`).
- Dos motores con el mismo módulo se declaran con nombres distintos (`name: baidu warp`, `engine: baidu`); cada uno necesita un `shortcut` propio o SearXNG no carga el segundo.
- La primera medición (2026-12-22) mostró que 44 búsquedas seguidas por la misma salida de WARP hacen que Google y Bing la bloqueen. El banco ya espera 20 s entre búsquedas (rama `banco-pausa`).

## Global Constraints

- Nunca se guarda quién buscó; el banco y las pruebas mandan siempre `memoria=no` (no ensucian la memoria con búsquedas de prueba).
- Ninguna línea de log nueva incluye el texto de la búsqueda.
- La pausa del banco queda en 20 s por defecto; ninguna prueba la baja.
- Sin intermediarios pagos para Google (Bright Data, SerpApi).
- Un motor de otro idioma (chino, ruso, coreano, checo) sólo entra si la búsqueda está en su idioma, o si un cliente lo pide por `engines`.
- Sin `SEARCHGIRL_MOTORES_IDIOMA` en el entorno, rige el valor por defecto: `zh:baidu,sogou,360search,quark;ru:yandex;ko:naver;cs:seznam`. Con `-` no se filtra nada.
- Lo que va al File Mount de producción se documenta en `searxng/settings.yml` del repo sin secretos (sin la clave de Brave, sin la URL del proxy). Diego lo pega; Claude nunca edita el File Mount ni lee secretos de EasyPanel.
- Un motor se queda si el banco mejora (spec): top 3 y MRR no bajan y la dependencia de Yahoo (sus "únicos") baja.
- Versión nueva: `0.8.0`, con su sección en `CHANGELOG.md` (lo exige un test).
- Commits: `git commit -F archivo`, terminados en `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`. No se pushea ni se deploya sin el OK de Diego.
- Tests de Go en Docker vía WSL (`golang:1.26`, volumen `sg-gomod`).

## Review Focus

1. Idioma con región o en mayúsculas (`zh-CN`, `ZH`, `ru-RU`): cuenta como `zh` / `ru`. Idioma vacío o `all`: ningún motor de otro idioma entra.
2. Un cliente pide por `engines` un motor de otro idioma con una búsqueda en castellano: se respeta el pedido, no se filtra.
3. El filtro por idioma y la separación de DuckDuckGo (`SEARCHGIRL_SIN_IDIOMA`) en la misma búsqueda: `disabled_engines` lleva los dos grupos juntos, sin pisarse.
4. `solo_motores=1` sin `engines`: 400 con un mensaje claro, no una búsqueda en toda la categoría. La caché distingue la búsqueda "sólo estos motores" de la búsqueda normal con los mismos motores.
5. Un motor apagado pedido con `solo_motores` que SearXNG no tiene cargado (`inactive`): la respuesta llega vacía con el motor entre los fallados o sin resultados, y el banco lo informa como "sin resultados", no como error del banco.

---

### Task 1: API `solo_motores` — consultar sólo los motores pedidos

**Files:**
- Modify: `internal/search/service.go` (Query, Search, clave de caché), `internal/searx/client.go` (Params), `internal/api/api.go` (handleSearch), `internal/mcpsrv/server.go` (searchIn)
- Test: `internal/searx/client_test.go`, `internal/search/service_test.go`, `internal/api/api_test.go`

**Interfaces:**
- Produces: `search.Query.SoloMotores bool`; `searx.Params.SoloMotores bool` (con true no se manda `categories` ni `disabled_engines`); API `solo_motores=1`; MCP `solo_motores` (bool, `omitempty`).

- [ ] **Step 1: Tests que fallan**
  - `TestParamsSoloMotoresNoMandaCategoria` (searx): con `Category: "general"`, `Engines: ["baidu"]`, `SoloMotores: true`, la URL pedida a SearXNG tiene `engines=baidu` y no tiene `categories` ni `disabled_engines`.
  - `TestSoloMotoresSinEnginesEsError` (search): `Query{Query: "x", SoloMotores: true}` → error que contiene `engines`; la API lo devuelve como 400.
  - `TestSoloMotoresCacheAparte` (search): la misma búsqueda con `Engines: ["baidu"]` con y sin `SoloMotores` llega dos veces a SearXNG (claves de caché distintas).
  - `TestSearchSoloMotores` (api): `GET /api/search?q=x&engines=baidu&solo_motores=1` llega al servicio con `SoloMotores: true`.
- [ ] **Step 2:** correrlos y verlos fallar (no compila: `SoloMotores` no existe).
- [ ] **Step 3:** implementar. La clave de caché suma `solo` cuando corresponde. Con `SoloMotores`, `searchSplit` no separa motores sin idioma (el cliente eligió los motores).
- [ ] **Step 4:** correr la suite completa; todo verde.
- [ ] **Step 5:** commit `feat(api): solo_motores para consultar sólo los motores pedidos`.

### Task 2: El banco sabe probar motores

**Files:**
- Modify: `internal/eval/cliente.go`, `cmd/searchgirl/eval.go`, `eval/README.md`
- Test: `internal/eval/cliente_test.go`, `cmd/searchgirl/eval_test.go`

**Interfaces:**
- Consumes: API `solo_motores` (Task 1), `memoria=no` (0.7.0).
- Produces: `eval.Opciones{Motores []string; Solo bool}`; `eval.Buscar(ctx, hc, base, token string, c Caso, op Opciones) (*searx.Response, error)`; flags `-motores a,b`, `-solo`, `-tipos t1,t2`. El reporte suma `motores`, `solo` y `tipos`.

- [ ] **Step 1: Tests que fallan**
  - `TestBuscarMandaMemoriaNo`: todo pedido del banco lleva `memoria=no`.
  - `TestBuscarMotoresSolo`: con `Opciones{Motores: ["baidu","sogou"], Solo: true}` el pedido lleva `engines=baidu,sogou` y `solo_motores=1`; sin `Solo`, no lleva `solo_motores`.
  - `TestRunEvalFiltraTipos`: banco con tipos `sitio`, `dato`, `chino`; `-tipos chino,dato` corre sólo esos casos (el servidor de prueba cuenta 2 pedidos) y el resumen dice 2 casos.
  - `TestRunEvalSoloSinMotores`: `-solo` sin `-motores` sale con código 2 y el mensaje de uso.
- [ ] **Step 2:** verlos fallar.
- [ ] **Step 3:** implementar. `-tipos` desconocido (ningún caso queda) sale con código 2 y dice qué tipos hay.
- [ ] **Step 4:** suite completa verde.
- [ ] **Step 5:** README del banco: cómo probar un motor (`searchgirl eval -motores baidu -solo -tipos chino -etiqueta prueba-baidu`). Commit `feat(eval): probar motores con -motores, -solo y -tipos`.

### Task 3: Motores de otro idioma sólo cuando la búsqueda está en su idioma

**Files:**
- Modify: `internal/search/service.go` (campo, `FromEnv`, `searchSplit`), `README.md` (fila de la variable)
- Test: `internal/search/idioma_test.go` (nuevo)

**Interfaces:**
- Produces: `search.Service.LanguageEngines map[string][]string` (idioma base en minúsculas → motores); `search.ParseLanguageEngines(s, def string) map[string][]string` (formato `zh:a,b;ru:c`; `-` = vacío); variable `SEARCHGIRL_MOTORES_IDIOMA` con el default de Global Constraints.

- [ ] **Step 1: Tests que fallan** (servidor SearXNG falso que anota la URL pedida y un catálogo de motores donde `baidu` y `yandex` están en `general`)
  - `TestMotoresDeOtroIdiomaSeApagan`: búsqueda `language=es` → `disabled_engines` contiene `baidu__general` y `yandex__general`.
  - `TestMotoresDelIdiomaEntran`: `language=zh-CN` → `disabled_engines` no contiene `baidu__general` y sí `yandex__general`; con `ZH` pasa lo mismo.
  - `TestIdiomaAllApagaTodos`: `language=all` → los dos apagados.
  - `TestEnginesExplicitoNoSeFiltra`: `language=es`, `Engines: ["baidu"]` → `baidu` no figura en `disabled_engines`.
  - `TestIdiomaYSinIdiomaJuntos`: `language=es` con DuckDuckGo en `SIN_IDIOMA` y en el catálogo → `disabled_engines` del pedido principal lleva `duckduckgo__general`, `baidu__general` y `yandex__general`.
  - `TestParseLanguageEngines`: el default parsea a 4 idiomas; `-` da mapa vacío; espacios y mayúsculas se normalizan.
- [ ] **Step 2:** verlos fallar.
- [ ] **Step 3:** implementar. Sólo se apagan los motores que están en el catálogo de la categoría (si el catálogo no responde, no se apaga nada, igual que `noLanguageFor`). El idioma base es lo anterior al primer `-`, en minúsculas.
- [ ] **Step 4:** suite completa verde.
- [ ] **Step 5:** commit `feat(search): motores de otro idioma sólo con búsquedas en su idioma`.

### Task 4: Casos del banco en chino, ruso, coreano y checo

**Files:**
- Modify: `eval/banco.json`, `eval/README.md`, `internal/eval/banco_test.go` (`TestBancoDelRepoEsValido`)

- [ ] **Step 1: Test que falla:** `TestBancoDelRepoEsValido` exige además al menos 3 casos de cada tipo `chino` (idioma `zh`), `ruso` (`ru`), `coreano` (`ko`) y `checo` (`cs`), con la consulta escrita en ese idioma (al menos un carácter fuera de ASCII en chino, ruso y coreano).
- [ ] **Step 2:** verlo fallar.
- [ ] **Step 3:** sumar 12 casos (3 por idioma), con aceptables de sitios propios de cada idioma (p. ej. `baike.baidu.com`, `zhihu.com`, `habr.com`, `ru.wikipedia.org`, `namu.wiki`, `seznam.cz`). Los 6 casos `mundo` (en castellano) quedan como están: los mide la etapa 4.
- [ ] **Step 4:** test verde; suite completa verde.
- [ ] **Step 5:** commit `feat(eval): casos en chino, ruso, coreano y checo`.

### Task 5: Bloque de prueba para SearXNG y versión 0.8.0

**Files:**
- Modify: `searxng/settings.yml` (bloque de prueba comentado y explicado), `DEPLOY.md` (sección "Probar motores nuevos"), `CHANGELOG.md`, `cmd/searchgirl/main.go` (versión), `README.md`

- [ ] **Step 1:** en `searxng/settings.yml`, un bloque de candidatos para la fase de prueba. Cada candidato en dos variantes, todas `disabled: true` (no entran en ninguna búsqueda normal):
  - directo: `name: <motor>` con `inactive: false` y `disabled: true`;
  - por WARP: `name: <motor> warp`, `engine: <módulo>`, `shortcut` propio, `network: residencial`, `disabled: true`.
  - Candidatos: `startpage`, `gmx`, `tonline`, `brave`, `baidu`, `sogou`, `360search`, `quark`, `yandex`, `naver`, `seznam`, `mwmbl`, `yacy`, `wiby`, `yep`. `mojeek` ya está; `marginalia`, sólo si el módulo no exige clave (mirar `searx/engines/marginalia.py`; si la exige, queda afuera y se anota).
- [ ] **Step 2:** validar el YAML arrancando la imagen `searxng/searxng:latest` en Docker con ese settings.yml y pidiendo `/config`: los 30 motores aparecen cargados y ninguno en la lista de `general` por defecto.
- [ ] **Step 3:** `DEPLOY.md`: dónde pegar el bloque en el File Mount (dentro de la lista `engines:` existente), que no cambia ninguna búsqueda normal y cómo sacarlo.
- [ ] **Step 4:** versión `0.8.0` y CHANGELOG (`solo_motores`, `SEARCHGIRL_MOTORES_IDIOMA`, banco que prueba motores, pausa de 20 s, casos en 4 idiomas). Suite completa verde.
- [ ] **Step 5:** commit `chore: 0.8.0 — probar y sumar motores nuevos`.

### Operación (después del deploy de 0.8.0, con el OK de Diego en cada paso)

- [ ] **O1. Línea de base con Google:** cuando una búsqueda suelta muestre a Google CSE respondiendo, correr el banco completo (`-etiqueta base-google`) con `banco` y, una sola vez, con `banco-brave`. Antes del 2027-01-01.
- [ ] **O2. Prueba de candidatos:** Diego pega el bloque de prueba en el File Mount y deploya SearXNG. Para cada variante, `searchgirl eval -motores <variante> -solo -tipos <tipos de su idioma>`: castellano `sitio,dato`; inglés `ingles` para los índices en inglés (`mwmbl`, `wiby`, `marginalia`); `chino`, `ruso`, `coreano`, `checo` para los suyos. Pausa de 20 s siempre.
  - Pasa una variante que responde en la mayoría de sus casos y acierta al menos uno. Si pasan las dos variantes de un motor, se queda la directa (no gasta el túnel de WARP).
- [ ] **O3. Configuración final:** los que pasaron, `disabled: false` en su categoría con la variante elegida; los de otro idioma quedan filtrados por `SEARCHGIRL_MOTORES_IDIOMA`. Se escribe en `searxng/settings.yml` del repo y Diego lo pega reemplazando el bloque de prueba.
- [ ] **O4. Comparación:** banco completo con `banco` (pausa de 20 s). Se queda si top 3 y MRR no bajan respecto de O1 y los "únicos" de Yahoo bajan. Si no, se saca el motor que más ruido agrega (el que más aparece sin acertar) y se vuelve a medir.
- [ ] **O5. Cierre:** resultados y decisiones en `eval/README.md` (qué motor entró, cuál no y por qué); commit; release `0.8.1` sólo si cambió código.
