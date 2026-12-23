# Changelog

Formato basado en [Keep a Changelog](https://keepachangelog.com/es/1.1.0/); versionado [SemVer](https://semver.org/lang/es/).

## [0.10.4] — 2026-12-23

### Cambiado
- **Lo que trae sólo Mwmbl ya no ocupa los primeros puestos.** Mwmbl engancha palabras sueltas
  ("una guía para plantar tomates" daba primero una guía de facturación). Ahora, lo que trae él solo
  vale la quinta parte; si otro motor coincide, no pierde nada. La lista se cambia con
  `SEARCHGIRL_MOTORES_FLOJOS`.
- **Bing web queda apagado** (`searxng/settings.yml`): traía resultados sin relación con la búsqueda.
  Hay que pegar el cambio en el `settings.yml` del servidor.

## [0.10.3] — 2026-12-23

### Cambiado
- **`mundo=1` busca afuera sólo en inglés.** Antes eran inglés, chino, ruso y coreano. En los 6 casos
  del banco, con inglés solo se encuentra lo mismo (6 de 6) en 27 s en vez de 88 s, y sin títulos a
  medio traducir. La búsqueda de siempre, en castellano, no cambia. Los otros idiomas se piden igual
  que antes (`mundo=en,zh`, o en "Mundo" en la página); para cambiar la lista de fábrica,
  `SEARCHGIRL_MUNDO_IDIOMAS`.

### Agregado
- **El banco mide sólo lo de afuera** (`searchgirl eval -mundo … -solo-mundo`), y el reporte anota
  cuántos resultados volvieron, qué motores fallaron y el aviso del mundo. Con `-solo-mundo` los
  motores que fallan afuera todavía no se anotan.

## [0.10.2] — 2026-12-23

### Cambiado
- **Lo de afuera va después de los primeros 10 de siempre.** Con `mundo`, los resultados de otros
  idiomas se intercalaban desde el puesto 1 y empujaban hacia abajo lo que se buscaba. Ahora los
  primeros 10 no se mueven y lo de afuera entra desde el 11, en la API, el MCP y la página. En el
  MCP, con `mundo` vuelven 20 resultados de fábrica en vez de 10.
- **La página no trae ningún idioma marcado en "Mundo".** Venían los 4 de fábrica y cada búsqueda
  mandaba 4 más a los mismos motores. Si ya habías elegido idiomas en ese navegador, se respetan.
  `mundo=1` en la API sigue usando `SEARCHGIRL_MUNDO_IDIOMAS`.

### Corregido
- **Un rechazo de Mojeek ya no frena a otros motores** (`searxng/settings.yml`). SearXNG pausa la
  red entera cuando un motor recibe un 403; Mojeek compartía la suya y los dejaba 3 minutos sin
  responder. Ahora va sin `network`. Hay que pegar el cambio en el `settings.yml` del servidor.

## [0.10.1] — 2026-12-22

### Corregido
- **Buscar en el mundo traduce los títulos con el modelo local.** Con Ollama (qwen3-vl 4B), traducir
  20 títulos con su resumen en un solo pedido pasaba el corte de 60 s y nada volvía traducido.
  Ahora se traducen sólo los títulos, de a 10 por pedido; el resumen queda en su idioma. Si una
  tanda falla, las otras siguen y `meta.aviso_mundo` dice "algunos títulos quedaron sin traducir".
  Se saca `resumen_original` de la respuesta.

## [0.10.0] — 2026-12-22

### Agregado
- **Buscar en el mundo.** Con `mundo=zh,en` (o `mundo=1` para la lista de fábrica, `en,zh,ru,ko`)
  la búsqueda se traduce a esos idiomas, se hace con los motores de cada uno y lo que trae vuelve
  traducido al castellano, mezclado con lo de siempre y marcado con su idioma
  (`idioma`, `titulo_original`). `mundo_original=1` lo deja sin traducir. Usa el modelo de la
  Respuesta IA: con Ollama es gratis, con Claude se paga. Anda en la API y en el MCP.
- **La página busca en el mundo.** En General, el selector "Mundo" elige los idiomas (se recuerda
  en el navegador). Lo de afuera llega aparte y no mueve la lista: aparece un aviso
  "Llegaron N resultados de afuera" y se suman al tocarlo, con el idioma y el título original.
- **El banco mide el mundo**: `searchgirl eval -mundo 1`.

## [0.9.1] — 2026-12-22

### Corregido
- **El MCP avisa cuando no pudo ordenar como se pidió.** Si un cliente pide `orden=modelo` y el
  modelo no está, tarda o contesta algo ilegible, el texto de la herramienta `search` lo dice,
  como ya decía qué motores no respondieron. La API ya lo avisaba en `meta.aviso_orden`.

## [0.9.0] — 2026-12-22

### Agregado
- **Orden por familia de índice.** Con `orden=familias`, un resultado que traen Bing, DuckDuckGo
  y Yahoo (que muestran el mismo índice) cuenta como un voto, no como tres. Las familias se
  cambian con `SEARCHGIRL_FAMILIAS`. Sin `orden`, todo sigue como antes (`searxng`) hasta que el
  banco diga cuál conviene.
- **El modelo puede reordenar.** Con `orden=modelo` (en la API y en el MCP), el modelo de la
  Respuesta IA reordena los primeros 20 de la primera página. Es más lento: lo pide el cliente
  que puede esperar, la página no lo usa. Si el modelo no contesta en
  `SEARCHGIRL_ORDEN_TIMEOUT` (30 s) o contesta algo ilegible, salen ordenados por familia y
  `meta.aviso_orden` dice por qué. `meta.orden` dice qué orden se aplicó.
- **El banco compara órdenes.** `searchgirl eval -orden familias` pide ese orden; el reporte
  suma cuánto tardó cada búsqueda.
- **Casos enterrados en el banco** (70 casos): búsquedas con la respuesta entre el puesto 4 y
  el 20. Medido con los tres órdenes, ninguno mejora al de SearXNG (números en el README):
  el de fábrica sigue siendo `searxng`.

## [0.8.1] — 2026-12-22

### Corregido
- **Una búsqueda vacía ya no queda en la caché.** Si todos los motores fallaban y la búsqueda
  volvía sin nada, repetirla durante el rato de la caché devolvía el mismo vacío sin volver a
  preguntarle a SearXNG. Ahora se vuelve a preguntar. Una búsqueda que sólo trae una respuesta
  directa (una cotización, por ejemplo) sí se guarda.

### Cambiado
- **Motores nuevos en SearXNG** (`searxng/motores-nuevos.yml` y `searxng/settings.yml`): Mwmbl
  en General, y 360 (chino), Yandex (ruso), Naver (coreano) y Seznam (checo) en su idioma,
  elegidos con el banco. t-online y Quark quedaron afuera: en producción no anduvieron. Ver
  DEPLOY.md, "Prender los motores nuevos".

## [0.8.0] — 2026-12-22

### Agregado
- **Probar un motor sin tocar a los demás.** Con `engines` y `solo_motores=1`, la API consulta
  sólo esos motores, sin sumar los de la categoría. Un motor que en SearXNG está cargado pero
  apagado se puede probar así sin que entre en las búsquedas de nadie. Sin `engines` responde
  400. Si SearXNG no tiene cargado el motor pedido (o está mal escrito), SearXNG busca en toda
  General sin avisar: eso se descarta y el motor figura entre los que fallaron. Los nombres van
  en minúsculas.
- **Motores de otro idioma, sólo en su idioma.** Baidu, Sogou, 360, Quark (chino), Yandex
  (ruso), Naver (coreano) y Seznam (checo) se apagan en las búsquedas de otro idioma, para que
  no metan ruido en las búsquedas en castellano. `zh-CN` cuenta como `zh`. Un cliente que los
  pide por `engines` los usa igual. Se configura con `SEARCHGIRL_MOTORES_IDIOMA` (`-` = sin
  filtro). Un nombre cubre sus variantes: `baidu` también apaga `baidu warp`.
- **El banco prueba motores.** `searchgirl eval -motores baidu -solo -tipos chino` corre sólo
  los casos de esos tipos contra esos motores. Las búsquedas del banco ya no van a la memoria
  (`memoria=no`). El banco suma 12 casos escritos en chino, ruso, coreano y checo (56 en total)
  y espera 20 segundos entre búsquedas (`-pausa`): 44 seguidas hicieron que Google y Bing
  bloquearan la salida de WARP. La tabla por motor suma la columna "respondió": en cuántos
  casos trajo al menos un resultado.
- **Bloque de prueba para SearXNG** (`searxng/prueba-motores.yml`): carga apagados Startpage,
  t-online, GMX, Brave sin API, Baidu, Sogou, 360, Quark, Yandex, Naver, Seznam, Mwmbl, YaCy,
  Wiby y Yep, cada uno directo y por WARP, para probarlos con el banco. Ver DEPLOY.md, "Probar
  motores nuevos".

## [0.7.0] — 2026-12-22

### Agregado
- **Memoria (opcional).** Con `SEARCHGIRL_DATABASE_URL` apuntando a un Postgres, Searchgirl
  guarda lo que traen los buscadores: cada búsqueda, sus resultados, en qué puesto salió cada
  uno, qué motores lo trajeron y el día. **Nunca guarda quién buscó**: ni cliente, ni token, ni
  usuario, ni IP, ni hora, ni cuántas veces se buscó algo; las tablas ni siquiera tienen dónde
  (lo controla un test). Repetir la misma búsqueda el mismo día no suma nada. Lo que nadie
  volvió a ver se olvida a los 180 días (`SEARCHGIRL_MEMORIA_DIAS`). Sin la variable, todo
  sigue como antes. Guardar nunca demora una búsqueda: va por una cola en segundo plano; si
  Postgres está lento o caído, Searchgirl busca igual, lo que no entra en la cola se descarta y
  el log lo dice; cuando la base vuelve, empieza a guardar sola. Es el primer paso para que
  Searchgirl no dependa de ningún buscador: lo que Google trae hoy queda aunque mañana deje de
  responder. Los motores privados (con token, como `braveapi`) nunca van a la memoria, porque
  sólo los usa quien tiene el token y su nombre diría quién buscó: se sacan de cada resultado y
  lo que sólo trajeron ellos no se guarda (`SEARCHGIRL_MOTORES_PRIVADOS`).
- **No guardar una búsqueda.** Un cliente puede pedir que una búsqueda no quede en la memoria:
  `memoria=no` en la API o `no_guardar` en la herramienta MCP. La marca no dice quién buscó.
- **Banco de prueba.** `searchgirl eval` corre 44 búsquedas fijas (`eval/banco.json`) contra la
  API de una Searchgirl y mide en qué puesto aparece la respuesta correcta: cuántas quedan en el
  top 3 y en el top 10, el promedio de 1/puesto y cuánto aporta cada motor. Escribe un reporte
  con fecha en `eval/resultados/`. Sirve para saber si un cambio de motores mejora o empeora.

## [0.6.8] — 2026-12-20

### Agregado
- **Motores privados también para la página.** Quien busca desde la página de Searchgirl (sesión
  con cookie, sin token) ahora se llama `interfaz`, y `SEARCHGIRL_SEARXNG_TOKENS` le puede
  habilitar un motor privado como a cualquier cliente: con `interfaz:token` la página consulta,
  por ejemplo, `braveapi`, aunque DuckDuckGo, Bing o Mojeek estén bloqueados. Sin esa entrada
  todo sigue igual. En el log, esas búsquedas dicen `cliente=interfaz` en vez de `cliente=-`.
- **Ritmo de búsquedas.** Searchgirl manda a SearXNG como mucho una búsqueda cada 3 segundos,
  sumando todos los clientes; las que llegan de golpe esperan su turno en orden. Una ráfaga de
  cientos de búsquedas en dos minutos dejaba bloqueados a casi todos los motores (DuckDuckGo,
  Bing, Mojeek, Google) y, al final, ni Yahoo respondía. Lo que sale de la caché no espera. Si la
  fila es tan larga que una búsqueda esperaría más de 60 segundos, la API responde 503 con
  `Retry-After` en vez de colgarla. En el log, `espera=2.4s` dice cuánto esperó. Se ajusta con
  `SEARCHGIRL_RITMO` (`0` lo apaga) y `SEARCHGIRL_RITMO_ESPERA_MAX`.

### Seguridad
- `go-jose` pasa a 4.1.6 (lo usa el inicio de sesión federado): corrige tres fallas publicadas
  que permitían colgar o tirar el proceso con un token armado a propósito.
- La imagen se compila con Go 1.26.12 y `golang.org/x/net` 0.64.0: corrigen tres fallas de
  `net/http` (consumo excesivo de CPU y una conexión por proxy HTTPS mal reutilizada).

## [0.6.7] — 2026-11-25

### Corregido
- **DuckDuckGo vuelve a traer resultados.** Pedía CAPTCHA en cada búsqueda porque Searchgirl le
  pasa el idioma (`es`) y DuckDuckGo lo convierte en una región (`es-es`); sin idioma responde
  bien, incluso por WARP. SearXNG aplica un solo idioma a todos los motores de un pedido, así
  que ahora Searchgirl le pregunta aparte, sin idioma, a la vez que el pedido principal (del que
  lo saca con `disabled_engines`), y junta los resultados como lo habría hecho SearXNG: un
  repetido queda una vez, con los motores y el puntaje de los dos. Si el pedido aparte falla,
  DuckDuckGo figura entre los que fallaron y queda lo del principal. Probado contra SearXNG real
  por WARP: 10 resultados de DuckDuckGo en cada una de tres búsquedas, y argentinos.
- Qué motores van sin idioma se elige con `SEARCHGIRL_SIN_IDIOMA` (por defecto `duckduckgo`;
  `-` para ninguno). Sólo aplica si el motor está activo en la categoría o se pidió por
  `engines`, y si la búsqueda tiene idioma.

## [0.6.6] — 2026-11-24

### Añadido
- **Una línea de log por búsqueda** que llega a SearXNG: cliente (nombre del token Bearer, `-` si
  es la interfaz), si fue con motores privados, motores que trajeron resultados con su cantidad y
  motores que fallaron. Nunca la consulta. Las búsquedas servidas desde la caché no la dejan.
  Sirve para ver desde los registros de Searchgirl si un motor privado pago, como `braveapi`, se
  consultó y respondió, cosa que los registros de SearXNG no muestran.

### Corregido
- DEPLOY.md decía que en los registros de `searxng` se veía la consulta a `braveapi`. No es así:
  sólo anotan los motores que fallan. Ahora explica cómo verificarlo con la línea nueva.

## [0.6.5] — 2026-11-24

### Añadido
- **Mojeek en General**, por el proxy. Tiene índice propio, no es Google ni Bing por detrás, así
  que suma resultados distintos. SearXNG lo trae inactivo porque a veces pide un captcha de
  prueba de trabajo; probado desde una IP hogareña, respondía. General queda con seis motores:
  DuckDuckGo, DuckDuckGo web, Bing, Yahoo, Mojeek y Google CSE.
- El settings.yml anota los motores probados y descartados, y los que funcionan con API key
  (braveapi, kagi, exaapi, marginalia, yandex_api).
- **Motores privados por cliente** (`SEARCHGIRL_SEARXNG_TOKENS=nombre:token,...`): un motor de
  SearXNG con `tokens: [...]` sólo se consulta cuando busca el cliente cuyo token Bearer se llama
  `nombre`, por la API, la Respuesta IA o el MCP. La interfaz y cualquier otro token buscan sin
  él. Sirve para una API paga con cupo: probado de punta a punta, el token `secretaria` consulta
  `braveapi` por API y por MCP, y `custodia` no. Sin la variable, nadie usa motores privados. La
  caché separa las búsquedas con y sin motores privados.
- **Brave Search API lista para habilitar** como motor privado: entrada `braveapi` comentada en
  el settings.yml (la clave y el token interno van sólo en el servidor), que sale directo y no
  por el proxy. DEPLOY.md, "Brave Search API sin pasarte de presupuesto": cómo habilitarla para
  un solo cliente, cuánto gasta, qué plan usar y cómo poner el tope del lado de Brave.

## [0.6.4] — 2026-11-24

### Añadido
- **Más motores en General, todos por el proxy**: `duckduckgo web`, que usa la API d.js del
  navegador y no la versión HTML que tira captcha, y Yahoo, para no depender sólo de Bing.
  Probados desde una IP hogareña: 34 resultados entre DuckDuckGo, DuckDuckGo web, Bing, Yahoo y
  Google CSE, ninguno sin respuesta.

### Corregido
- **Google CSE de Imágenes salía directo desde el VPS** y lo bloqueaban ("unusual traffic"):
  ahora también va por la red `residencial`.

## [0.6.3] — 2026-11-24

### Añadido
- **Varios proxies que se turnan.** La red `residencial` de `searxng/settings.yml` documenta la
  forma de lista (`all://` con varias URLs): SearXNG los usa por turno, pedido a pedido, y el
  reintento sale por el siguiente.

### Corregido
- **El reintento no cubría los bloqueos.** SearXNG sólo reintenta cuando no conecta; si el
  buscador respondía 403 o 429, no reintentaba, al revés de lo que decían el settings.yml y
  DEPLOY.md de 0.6.2. La red `residencial` suma `retry_on_http_error: [403, 429, 503]`.

## [0.6.2] — 2026-11-24

### Corregido
- **General en 0 resultados en un VPS.** DuckDuckGo, Bing y Google CSE rechazan las búsquedas
  que llegan desde la IP de un datacenter y quedaban todos "sin respuesta", mientras Noticias
  andaba. `searxng/settings.yml` los manda ahora por una red `residencial`: así como viene sale
  directo, y en un VPS se le pone el proxy residencial con una línea. Wikipedia y Wikidata salen
  directo. Cómo configurarlo en DEPLOY.md, "General en 0 resultados en un VPS".
- **Wikipedia y Wikidata no cargaban con SearXNG 2026.11.** La versión nueva exige
  `general.contact_url`; el settings.yml trae la URL del proyecto y se cambia con
  `SEARXNG_CONTACT_URL`. A Wikidata se le sube el timeout a 6 s.

### Cambiado
- Los motores de General quedan declarados en el settings.yml en vez de depender de los valores
  por defecto de SearXNG, que cambiaron en 2026.11 (apaga Google, Bing y Brave, desactiva
  Startpage y Mojeek). Google y Brave quedan apagados: responden 403 y 429 incluso desde una IP
  hogareña.
- DEPLOY.md toma el settings.yml del repo en lugar de una copia en línea.

## [0.6.1] — 2026-11-20

### Añadido
- **Cada deploy dice su versión y qué cambia.** Lo primero que escribe el contenedor al levantar
  (EasyPanel > servicio > Registros) es un cartel con la versión, la fecha y las novedades de esa
  versión, sacadas de este CHANGELOG, que ahora va embebido en el binario.
- **Aviso de Novedades en la interfaz**: al entrar después de una actualización aparece una sola
  vez (por navegador) lo que cambió desde la última versión que viste. El historial queda en el
  menú, **Novedades**, y en **Acerca de** con el enlace "Qué cambió". Lo sirve
  `GET /api/novedades`, detrás del mismo acceso que el resto de la API.
- **Cada versión publicada queda en GitHub**: la imagen se etiqueta también `:X.Y.Z` (con el
  label OCI de versión), se crea el Release `vX.Y.Z` con estas notas y el resumen de la corrida
  de Actions las muestra. Sin la sección de la versión en el CHANGELOG, la imagen no se publica.

### Cambiado
- Las acciones del CI pasan a sus versiones que corren sobre Node 24.

### Seguridad
- `golang.org/x/net` a v0.62.0: corrige las vulnerabilidades que govulncheck marcaba en v0.56.0
  (entre ellas GO-2026-6860, en el parser HTML que usa la lectura de URLs).

## [0.6.0] — 2026-07-05

### Añadido
- **Panel "Conexión · API y MCP" en la UI** (solo admin): emitir/revocar tokens Bearer para conectar apps y agentes (Claude Code, n8n, scripts) a la API y al servidor MCP. Muestra la URL del /mcp y de la API, la lista de tokens (etiqueta, creado, vence, revocar), un formulario con etiqueta + expiración (no vence / 30 / 90 / 365 días), y al emitir muestra el secreto una sola vez + el JSON de .mcp.json + el comando `claude mcp add`, cada uno con botón copiar.
- Token store persistente (`internal/tokens`) en el volumen /config (`tokens.json`, guarda solo el hash sha256, nunca el secreto). Los tokens emitidos desde la UI conviven con los de `SEARCHGIRL_MCP_TOKEN` (env): auth valida contra ambos vía un verifier. Sin volumen, viven en memoria hasta reiniciar.

## [0.5.2] — 2026-07-05

### Cambiado
- Federado: la pantalla de login vuelve a ser la card con branding Searchgirl ("Entrar con Lockatus", colores fucsia), pero ahora se sirve del lado del servidor apenas se detecta que no hay sesión — así aparece de inmediato, sin el flash del buscador que había antes ni el redirect directo al hub de v0.5.1.

## [0.5.1] — 2026-07-05

### Corregido
- Federado: una navegación de página sin sesión ahora redirige en el servidor directo a `/auth/login` (302) en vez de servir la SPA y decidir en el cliente. Elimina el flash del buscador antes de la pantalla de Lockatus. Los assets y las llamadas a la API no se ven afectados; `/auth/login` no entra en loop.

## [0.5.0] — 2026-07-05

### Añadido
- **Panel "Modelo IA" en la UI** (solo admin): elegí proveedor y modelo del modo Respuesta IA en runtime, sin redeploy. Dropdown de presets (Ollama / OpenRouter / Personalizado) que autocompleta la base URL, botón "cargar modelos" que lista los del servicio agrupados en recomendados/todos, campo API key con ojito, botones Probar y Guardar. El proveedor pasa a ser runtime-switchable (`llm.Store` envuelve al activo y cae a las env vars cuando no hay nada guardado).
- Persistencia de la elección en un volumen `/config` (`SEARCHGIRL_CONFIG_DIR`, `llm.json`); sin volumen, la elección vive en memoria hasta el reinicio (la UI lo avisa).
- Gate por rol: el panel y sus endpoints (`/api/settings`, `/api/settings/test`, `/api/settings/models`) solo los ve/usa un admin (federado `role==admin`; login local; standalone en loopback). `auth.IsAdmin`, `api` expone `llm.can_configure`.

## [0.4.2] — 2026-07-05

### Corregido
- **Bug de raíz**: `Response.Clone()` (usado por la caché en cada búsqueda) construía los slices con base `nil`, así que un `answers`/`infoboxes`/`corrections` vacío colapsaba a `nil` y serializaba como `null` en el JSON. La UI hacía `for...of` sobre eso y fallaba con "answers is not iterable" en búsquedas sin respuestas directas. Ahora `Clone()` usa base `[]T{}` y preserva los arrays vacíos como `[]`. Test de regresión por el path real (a través de `Clone`).
- Blindaje adicional en el frontend (defensa en profundidad): la vista de resultados coacciona a array cualquier lista del backend antes de iterar, para degradar en vez de romperse ante un shape inesperado.

## [0.4.1] — 2026-07-05

Ronda dinámica de auditoría (instancia viva) sobre v0.4.0: DAST (nuclei, 0 hallazgos en 1160 templates), carga (k6, p95 37ms bajo 30 VUs, rate limiter activo), mutation testing (gremlins en `internal/searx`, 70% de eficacia) y accesibilidad (axe WCAG 2.2 AA).

### Corregido
- Contraste de color (WCAG 2.2 AA): los títulos de resultados y los links de acento sobre fondo claro usaban el fucsia `#d6336c` (4.42:1, por debajo del 4.5 requerido) y el texto de motores tenía `opacity` que lo aclaraba. Se introdujo el token `--accent-ink` (fucsia oscurecido para texto sobre claro; acento normal en oscuro) y se quitó la opacity. Home y resultados quedan en 0 violaciones AA en claro y oscuro.

## [0.4.0] — 2026-07-04

Endurecimiento tras auditoría de seguridad multidimensional (0 hallazgos críticos; remediación de 1 alto + 5 medios + varios bajos).

### Añadido
- Tests del flujo OIDC completo (`handleCallback`): state desconocido/expirado, nonce mismatch, audiencia incorrecta, happy path y anti-replay del state.
- Tests de `ServeThumb` (guard SSRF del proxy de miniaturas): rechaza direcciones privadas, valida el esquema y sirve solo imágenes.
- `govulncheck` en el pipeline de CI (con toolchain `stable` para escanear contra la stdlib parcheada).
- Rangos reservados extra en el guard SSRF: Carrier-Grade NAT (`100.64.0.0/10`) y `240.0.0.0/4`.
- `SECURITY.md`, `CONTRIBUTING.md`, `CHANGELOG.md` y `.github/dependabot.yml`.

### Cambiado
- El servidor HTTP ahora usa `http.Server` con `ReadHeaderTimeout`/`ReadTimeout`/`WriteTimeout`/`IdleTimeout` y `MaxHeaderBytes` (mitiga Slowloris).
- Los mensajes de error de fallos de backend se sanitizan: el cliente recibe un mensaje genérico y el detalle se loguea server-side (no se filtran URL interna de SearXNG, lógica SSRF ni motivos de rechazo OIDC).
- El banner de arranque ya no imprime la URL interna de SearXNG.
- El endpoint `/thumb` entra al rate limiter por IP.
- Las GitHub Actions están pinneadas por SHA; `packages: write` acotado al job que publica la imagen.
- La imagen base del Dockerfile está pinneada por digest.

## [0.3.0] — 2026-07-04

### Añadido
- Tokens Bearer múltiples con nombre (`SEARCHGIRL_MCP_TOKEN=claude:...,n8n:...`) con revocación individual; `/auth/me` reporta `token_name`.
- `SEARCHGIRL_TRUSTED_PROXIES` para resolver la IP real del cliente vía `X-Forwarded-For` detrás de un reverse proxy; `SEARCHGIRL_RATE_RPS`/`SEARCHGIRL_RATE_BURST` configurables.

## [0.2.0] — 2026-07-04

### Añadido
- Login local standalone (`SEARCHGIRL_USER`/`SEARCHGIRL_PASS`) con la pantalla de entrada estándar Escriba. Ignorado en modo federado por contrato de la suite.

## [0.1.0] — 2026-07-04

### Añadido
- Primera versión: buscador de la Suite Escriba sobre SearXNG con interfaz web, API REST, servidor MCP (`search`, `url_read`, `answer`) y modo Respuesta IA opcional con citas.
- Cuatro modos de auth: abierto (loopback), login local, token Bearer y federado con Lockatus (OIDC PKCE).
- Guard SSRF con verificación de IP en tiempo de dial; caché in-memory con TTL y singleflight.
