<p align="center"><img src="internal/web/assets/searchgirl.svg" width="80" alt="Searchgirl"></p>

# Searchgirl

**El buscador de la Suite Escriba. By SearXNG.**

Metabúsqueda privada con cuatro caras en un solo binario: **interfaz web**, **API REST**,
**servidor MCP** para agentes/LLMs, y un modo **Respuesta IA** opcional que sintetiza
respuestas con citas. Sin tracking, sin perfiles: los motores ven a tu servidor, nunca a vos.

## Qué es (y qué no es)

Searchgirl es una **capa de valor sobre [SearXNG](https://github.com/searxng/searxng)**, el
metabuscador open source que agrega resultados de decenas de motores. SearXNG corre como
contenedor oficial **sin modificar**, interno y no expuesto; Searchgirl lo consume por HTTP y
le suma la API normalizada, el MCP, la UI de la familia Escriba y la síntesis con LLM.

No es un fork: SearXNG sigue siendo AGPL-3.0 en su contenedor, y Searchgirl (MIT) solo habla
con él por la red. Si algún día modificás SearXNG, esas modificaciones sí son AGPL.

## Arranque rápido (1 minuto)

Necesitás Docker (Docker Desktop en Windows/Mac, o docker-ce en un VPS).

```bash
git clone https://github.com/diegoparras/searchgirl
cd searchgirl
docker compose up -d --build
```

Abrí **http://localhost:8089** y listo: buscador privado andando.

## Las cuatro caras

### 1. Interfaz web

`http://localhost:8089` — home con sugerencias, resultados por categoría (General, Noticias,
Imágenes, Videos, Ciencia, IT…), filtros de idioma/fecha/SafeSearch, respuestas directas e
infoboxes, tema claro/oscuro. Las miniaturas pasan por el proxy propio (`/thumb`): tu
navegador nunca toca los hosts de los motores.

### 2. API REST

| Endpoint | Qué hace |
|---|---|
| `GET /api/search?q=...` | Búsqueda. Params: `category`, `language`, `time_range` (day/week/month/year), `safesearch` (0-2), `page`, `engines` |
| `GET /api/suggest?q=...` | Autocompletado |
| `POST /api/answer` | Síntesis IA con citas: `{"query": "...", "fetch_pages": true}` — 503 sin LLM |
| `POST /api/read` | URL → Markdown: `{"url": "https://..."}` |
| `GET /api/engines` · `/api/categories` | Catálogo de motores/categorías |
| `GET /api/config` | Versión, modo de auth, LLM disponible |
| `GET /healthz` | Vida |

```bash
curl "http://localhost:8089/api/search?q=searxng&category=news&time_range=week"
```

La respuesta es un shape **normalizado y estable** (dedup por URL, score, dominio, fechas
ISO), independiente del JSON crudo de SearXNG.

**Orden de los resultados** (`orden`, también en la herramienta `search` del MCP):

- `searxng`: el puntaje de SearXNG, que suma un voto por cada motor que trajo el resultado.
- `familias`: cuenta un voto por **índice**. DuckDuckGo y Yahoo muestran resultados de Bing,
  así que un resultado de los tres vale uno, no tres (`SEARCHGIRL_FAMILIAS`).
- `modelo`: además, el modelo configurado para la Respuesta IA reordena los primeros 20 de la
  primera página. Es más lento: lo pide el cliente que puede esperar. Si no hay modelo, tarda
  más de `SEARCHGIRL_ORDEN_TIMEOUT` o contesta algo ilegible, la respuesta sale ordenada por
  familias y lo dice en `meta.aviso_orden`. `meta.orden` dice qué orden se aplicó. **Con Claude
  configurado como modelo, cada reordenamiento se paga**; con Ollama es gratis.

Sin `orden` rige el de fábrica (`searxng`). La página web no lo manda.

En los tres, lo que trajo **sólo** un motor ruidoso (`SEARCHGIRL_MOTORES_FLOJOS`, Mwmbl) vale la
quinta parte, para que no ocupe los primeros puestos. Si otro motor trae lo mismo, no pierde nada.

Medido con el banco el 22/12/2026 (70 casos; MRR = qué tan arriba aparece la respuesta, 1 es
siempre primera):

| Orden | 56 casos de siempre (top 3 · MRR) | 14 enterrados (top 10 · MRR) | Tiempo por búsqueda |
|---|---|---|---|
| `searxng` | 51 · 0,850 | 7 · 0,176 | 2,2 s |
| `familias` | 48 · 0,779 | 11 · 0,167 | 2,0 s |
| `modelo` (qwen3-vl 4B en Ollama) | 48 · 0,832 | 10 · 0,155 | 9,4 s (máx. 14 s) |

Por eso el de fábrica sigue siendo `searxng`. Contar a Bing, DuckDuckGo y Yahoo como un solo
voto empeora los casos de siempre: que coincidan es una buena señal. El modelo local tarda más del
cuádruple y tampoco mejora; con un modelo más grande el resultado puede ser otro, y el banco
sirve para medirlo (`searchgirl eval -orden modelo`).

**Buscar en el mundo** (`mundo`, también en la herramienta `search` del MCP): traduce la búsqueda
a otros idiomas, la hace con los motores de cada idioma (360search en chino, Yandex en ruso,
Naver en coreano) y devuelve lo que encuentra con el título traducido al castellano, después de
los primeros 10 de siempre, que no se mueven. Desde el puesto 11 se intercala con el resto según
el puntaje de SearXNG. El resumen queda en su idioma. En el MCP, con `mundo` vuelven 20
resultados de fábrica en vez de 10.

- `mundo=zh,en`: códigos separados por coma (`en`, `zh`, `ru`, `ko`, `ja`, `cs`, `de`, `fr`,
  `pt`, `it`); `mundo=1`: la lista de fábrica (`SEARCHGIRL_MUNDO_IDIOMAS`, sólo `en`). Un
  idioma igual al de la búsqueda se saltea.
- Cada resultado de afuera trae `idioma` y `titulo_original` con el título como estaba.
  `mundo_original=1` los deja sin traducir (más rápido).
- Los títulos se traducen de a 10 por pedido al modelo: con un modelo local chico, 20 títulos con
  su resumen no llegaban antes del corte de 60 s. Si una tanda falla, las otras siguen, y
  `meta.aviso_mundo` dice "algunos títulos quedaron sin traducir".
- `solo_mundo=1` devuelve sólo los de afuera (lo usa la página, que los suma cuando se toca el
  aviso). Sólo en la primera página.
- `meta.mundo` dice qué idiomas se consultaron y `meta.aviso_mundo` qué no se pudo hacer (sin
  modelo, el ritmo ocupado, más de `SEARCHGIRL_MUNDO_TIMEOUT`). La búsqueda de siempre vuelve
  igual.
- Usa el modelo de la Respuesta IA para traducir: **con Claude, cada búsqueda con mundo se paga**
  (un pedido para la búsqueda y uno por cada 10 títulos); con Ollama es gratis. Cada idioma es una
  búsqueda más que pasa por el ritmo, y no usa motores pagos como Brave.
- Las marcas y los nombres propios no se traducen: las palabras con mayúscula (salvo la primera)
  y lo que va entre comillas se agregan si el modelo las pierde. Para proteger una marca en
  minúscula, ponela entre comillas: `zapatillas "topper"`.

### 3. MCP (para Claude Code, Claude Desktop o cualquier cliente MCP)

El servidor MCP corre en `http://localhost:8089/mcp` (transporte streamable HTTP). Tools:

- **`search`** — metabúsqueda con `category`, `language`, `time_range`, `max_results`.
- **`url_read`** — trae una URL pública como Markdown (con guarda SSRF).
- **`answer`** — búsqueda + síntesis con citas `[n]` (solo aparece si hay LLM configurado).

```bash
# Claude Code:
claude mcp add --transport http searchgirl http://localhost:8089/mcp
```

¿Stdio? El mismo binario: `searchgirl serve` (sin `-http`) habla MCP por stdio; necesita
alcanzar SearXNG (descomentá el mapeo `127.0.0.1:8090:8080` en el compose y exportá
`SEARXNG_URL=http://localhost:8090`). Para lo cotidiano, el `/mcp` HTTP es lo recomendado.

### 4. Respuesta IA (opcional, OFF por defecto)

Con un modelo configurado, aparece el botón **Respuesta IA** en la UI, el endpoint
`POST /api/answer` y la tool MCP `answer`: busca, toma las mejores fuentes y redacta una
respuesta corta **citando [1][2]**, con la lista de fuentes al pie. Sin modelo, todo lo demás
funciona igual.

```bash
# Anthropic (nativo):
ANTHROPIC_API_KEY=sk-ant-...            # opcional: ANTHROPIC_MODEL

# o cualquier endpoint OpenAI-compatible — Ollama local, OpenRouter, DeepSeek:
LLM_BASE_URL=http://host.docker.internal:11434/v1
LLM_MODEL=qwen2.5:7b
```

## Configuración

| Variable | Default | Qué controla |
|---|---|---|
| `SEARCHGIRL_ADDR` | `:8080` | Dirección HTTP donde escucha (equivale al flag `-http`; vacío = MCP por stdio) |
| `SEARXNG_URL` | `http://searxng:8080` | URL del SearXNG interno |
| `SEARXNG_TIMEOUT` | `10s` | Timeout por búsqueda |
| `SEARXNG_SECRET` | — | `secret_key` del contenedor SearXNG |
| `SEARCHGIRL_DEFAULT_LANGUAGE` | `es` | Idioma por defecto |
| `SEARCHGIRL_SAFESEARCH` | `0` | SafeSearch por defecto (0/1/2) |
| `SEARCHGIRL_CACHE_TTL` | `5m` | TTL de caché de búsquedas (`0` la apaga) |
| `SEARCHGIRL_CACHE_MAX` | `512` | Tope de entradas de caché |
| `SEARCHGIRL_FETCH_MAX_BYTES` | `2097152` | Tope de descarga en `url_read` |
| `SEARCHGIRL_FETCH_ALLOW_PRIVATE` | `0` | Permitir IPs privadas en `url_read` (guarda SSRF) |
| `ANTHROPIC_API_KEY` / `ANTHROPIC_MODEL` | — | Proveedor Anthropic (prioridad si está) |
| `LLM_BASE_URL` / `LLM_MODEL` / `LLM_API_KEY` | — | Proveedor OpenAI-compatible (default; lo elegido desde la UI tiene prioridad) |
| `SEARCHGIRL_CONFIG_DIR` | — | Directorio (volumen) donde persiste el modelo elegido desde la UI (`llm.json`). Sin esto, la elección no sobrevive reinicios |
| `LLM_REFERER` | — | `HTTP-Referer` enviado al proveedor OpenAI-compatible (atribución de app en OpenRouter) |
| `SEARCHGIRL_USER` / `SEARCHGIRL_PASS` | — | Login local standalone: un usuario, pantalla de entrada estándar Escriba |
| `SEARCHGIRL_MCP_TOKEN` | — | Tokens Bearer para API+MCP. Varios con nombre: `claude:abc...,n8n:def...` — revocar uno no rota los demás |
| `SEARCHGIRL_SEARXNG_TOKENS` | — | Motores privados de SearXNG por cliente: `nombre:token,...`. `nombre` es el de un token Bearer (el de la variable de arriba o la etiqueta del panel Conexión) y `token`, uno de los `tokens:` de un motor en el settings.yml. Sólo esos clientes consultan esos motores (p. ej. una API paga como `braveapi`). La página de Searchgirl se llama `interfaz`: `interfaz:token` le habilita el motor a quien busca desde ahí |
| `SEARCHGIRL_SIN_IDIOMA` | `duckduckgo` | Motores que se consultan sin idioma, en un pedido aparte a SearXNG, y se juntan con el resto. DuckDuckGo pide CAPTCHA cuando la búsqueda lleva idioma. `-` = ninguno |
| `SEARCHGIRL_MOTORES_IDIOMA` | `zh:baidu,sogou,360search,quark;ru:yandex;ko:naver;cs:seznam` | Motores de un idioma: sólo entran cuando la búsqueda está en ese idioma (`zh-CN` cuenta como `zh`), así no meten ruido en las búsquedas en castellano. Un cliente que los pide por `engines` los usa igual. `-` = sin filtro |
| `SEARCHGIRL_FAMILIAS` | `google:google,startpage;bing:bing,duckduckgo,yahoo;brave:brave,braveapi` | Motores que comparten índice: con `orden=familias` cuentan un solo voto. Un nombre cubre sus variantes (`google` cubre `google cse`, `brave` cubre `brave.news`); un motor que no figura es su propia familia. Reemplaza entera a la de fábrica. `-` = cada motor solo |
| `SEARCHGIRL_MOTORES_FLOJOS` | `mwmbl` | Motores que traen mucho ruido: lo que trae sólo alguno de ellos pesa la quinta parte. Con `solo_motores=1` no se aplica. `-` = ninguno |
| `SEARCHGIRL_ORDEN_TIMEOUT` | `30s` | Lo más que se espera al modelo con `orden=modelo`. `0` = sin límite |
| `SEARCHGIRL_MUNDO_IDIOMAS` | `en` | Idiomas de `mundo=1`, separados por coma. En la página no viene ninguno marcado: se eligen en "Mundo" |
| `SEARCHGIRL_MUNDO_TIMEOUT` | `90s` | Lo más que espera todo el mundo de una búsqueda (traducir, buscar en cada idioma, traducir de vuelta). Pasado eso devuelve lo que llegó y lo avisa. `0` = sin límite |
| `SEARCHGIRL_RITMO` | `3s` | Como mucho una búsqueda a SearXNG cada tanto, para todos los clientes juntos; las que llegan de golpe esperan su turno en fila. Los motores bloquean una dirección que les manda ráfagas. Lo que sale de la caché no espera. `0` = sin ritmo |
| `SEARCHGIRL_RITMO_ESPERA_MAX` | `60s` | Lo más que una búsqueda espera su turno; si la fila es más larga, la API responde 503 con `Retry-After` |
| `SEARCHGIRL_DATABASE_URL` | — | Postgres para la memoria (`postgres://usuario:clave@host:5432/base?sslmode=disable`). Guarda búsquedas, resultados, motores y el día; nunca quién buscó. Vacío = sin memoria. Con la base caída Searchgirl busca igual |
| `SEARCHGIRL_MEMORIA_DIAS` | `180` | La memoria olvida lo que nadie volvió a ver en estos días |
| `SEARCHGIRL_MOTORES_PRIVADOS` | `braveapi` | Motores con token que nunca van a la memoria: como sólo los usa quien tiene el token, su nombre diría quién buscó. Se sacan de cada resultado y lo que sólo trajeron ellos no se guarda (la respuesta al cliente no cambia). Sumá acá cualquier otro motor privado |
| `SEARCHGIRL_TRUSTED_PROXIES` | — | IPs/CIDRs del reverse proxy (coma-separados). Con esto el rate limit usa la IP real del cliente vía `X-Forwarded-For` |
| `SEARCHGIRL_RATE_RPS` / `SEARCHGIRL_RATE_BURST` | `20` / `60` | Rate limit por IP en API, MCP y login (`RPS=0` lo desactiva) |
| `AUTH_MODE` | vacío | `federado` activa OIDC con Lockatus |
| `LOCKATUS_ISSUER` / `LOCKATUS_CLIENT_ID` / `LOCKATUS_REDIRECT_URI` | — | Requeridas en federado |
| `SECRET_KEY` | aleatoria | HMAC de la cookie de sesión |
| `COOKIE_SECURE` | `0` | `1` detrás de HTTPS |
| `SEARCHGIRL_ALLOW_INSECURE` | `0` | Permite servir sin auth en interfaz pública (bajo tu responsabilidad) |

**Login local (standalone):** para una instalación propia con pantalla de entrada, definí en
un `.env` junto al compose:

```bash
SEARCHGIRL_USER=diego
SEARCHGIRL_PASS=una-clave-larga
SECRET_KEY=un-secreto-para-la-cookie   # opcional; si falta, las sesiones se reinician con el contenedor
```

Aparece el login estándar de la familia Escriba (card con ojito en la clave) y todo — UI, API,
MCP, miniaturas — queda gateado hasta iniciar sesión. Es un único usuario, sin base de datos.
En modo **federado estas variables se ignoran**: el contrato de la suite prohíbe un login local
conviviendo con el SSO.

**Fail-safe y exposición:** el compose publica el puerto **solo en 127.0.0.1** por defecto —
sin auth, nadie más que tu máquina lo alcanza. Para abrirlo a la red (LAN/VPS): poné auth
(`SEARCHGIRL_USER`+`SEARCHGIRL_PASS`, `SEARCHGIRL_MCP_TOKEN` o federación) y
`SEARCHGIRL_BIND=0.0.0.0` en el `.env`. Si corrés el binario pelado (sin Docker) en una
interfaz no-loopback sin auth, se niega a arrancar (un buscador abierto es un proxy gratis
para cualquiera); `SEARCHGIRL_ALLOW_INSECURE=1` lo fuerza bajo tu responsabilidad.

## Modo suite (federado con Lockatus)

En el `docker-compose.suite.yml` de la Suite Escriba, Searchgirl entra en el puerto **8089**
con `AUTH_MODE=federado`: login único vía Lockatus (PKCE S256, cookie HMAC), sin login local.
El acceso se gobierna desde la matriz del hub (roles `admin`/`usuario`). El seed
(`lockatus/scripts/seed-suite.mjs`) ya registra el cliente `searchgirl`.

## Deploy en paneles

Guía punta a punta para **Easypanel** (servicios, mounts, dominio, HTTPS, troubleshooting) en
[DEPLOY.md](DEPLOY.md). **Dokploy**, **Coolify** y **Portainer**: pegá el `docker-compose.yml`
de este repo, seteá `SEARXNG_SECRET` (y `COOKIE_SECURE=1` si el panel te da HTTPS) y publicá
el puerto 8089 detrás del reverse proxy del panel.

### Versión y novedades de cada deploy

Cada deploy sube el *patch* de la versión (la constante `version` de `cmd/searchgirl/main.go`)
y agrega su sección `## [X.Y.Z]` al [CHANGELOG.md](CHANGELOG.md), que va embebido en el binario
(un test y el CI exigen esa sección: sin ella la imagen no se publica). Lo primero que escribe el
contenedor al levantar (en EasyPanel: servicio > Registros) es un cartel con la versión, la fecha
y qué cambia. En la interfaz, al entrar después de una actualización aparece una sola vez el
aviso **Novedades** (el historial queda en el menú y en **Acerca de**, "Qué cambió"). En GitHub,
la imagen se etiqueta también `:X.Y.Z` y se crea el Release `vX.Y.Z` con esas notas;
`searchgirl notas` las imprime en markdown.

## SearXNG por dentro

La config vive en [`searxng/settings.yml`](searxng/settings.yml):

- `search.formats: [html, json]` — **imprescindible**: sin `json` la API devuelve 403.
- `server.limiter: false` — SearXNG no está expuesto; el rate limit lo pone Searchgirl.
- `autocomplete: duckduckgo` — habilita `/api/suggest`.

¿Motores? SearXNG trae ~200 activos por defecto. Para curarlos, agregá al `settings.yml`:

```yaml
use_default_settings:
  engines:
    remove: [qwant, startpage]   # los que te fallen seguido
```

y `docker compose restart searxng`.

## Desarrollo

```bash
go test ./...          # unit tests (cliente searx, normalización, MCP, auth, SSRF, caché)
go build ./cmd/searchgirl
```

Estructura: `internal/searx` (cliente+normalización) · `internal/search` (servicio+caché) ·
`internal/api` · `internal/mcpsrv` · `internal/answer` (síntesis con citas) · `internal/llm`
(Anthropic + OpenAI-compatible) · `internal/fetch` (URL→Markdown, SSRF) · `internal/auth`
(OIDC Lockatus) · `internal/web` (SPA embebida).

## Licencia y créditos

Searchgirl es **MIT** (ver [LICENSE](LICENSE)).

El motor de metabúsqueda es **[SearXNG](https://github.com/searxng/searxng)** (AGPL-3.0),
consumido como servicio separado y sin modificaciones — gracias a su comunidad por años de
trabajo en búsqueda privada. Searchgirl no estaría acá sin ellos.

---

Diego Parras · Ecosistema Escriba
