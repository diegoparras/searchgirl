# Desplegar Searchgirl

Searchgirl son **dos contenedores**: la app (imagen pública `ghcr.io/diegoparras/searchgirl`)
y su SearXNG interno (imagen oficial, nunca expuesto). Esta guía es punta a punta para
**Easypanel**; al final hay atajos para Dokploy/Coolify/Portainer y VPS pelado.

---

## Easypanel, punta a punta

Partís de un VPS con Easypanel andando (`curl -sSL https://get.easypanel.io | sh`).

### 1. Crear el proyecto

Easypanel → **Create Project** → nombre `searchgirl`.

> Dentro de un proyecto, los servicios se ven entre sí por DNS interno con el hostname
> `<proyecto>_<servicio>` (p.ej. `searchgirl_searxng`). Lo usamos en el paso 3.

### 2. Servicio `searxng` (el motor, interno)

**+ Service → App**, nombre `searxng`:

- **Source → Docker Image**: `ghcr.io/searxng/searxng:latest`
- **Environment**:
  ```
  SEARXNG_SECRET=<64 hex al azar>        # openssl rand -hex 32
  ```
- **Mounts → File Mount**, ruta `/etc/searxng/settings.yml`, contenido: el archivo
  [`searxng/settings.yml`](searxng/settings.yml) del repo, entero
  ([versión cruda](https://raw.githubusercontent.com/diegoparras/searchgirl/main/searxng/settings.yml)).
  Lo imprescindible es `json` en `search.formats`: sin eso la API devuelve 403. El resto
  fija los motores de General y les arma la red del proxy (ver el punto siguiente).
- **Proxy residencial (recomendado en un VPS)**: en ese mismo File Mount, descomentá la
  línea `proxies:` de la red `residencial` y poné tu proxy:
  ```yaml
  outgoing:
    networks:
      residencial:
        retries: 1
        retry_on_http_error: [403, 429, 503]
        proxies: http://USUARIO:CLAVE@HOST:PUERTO
  ```
  Con dos o más proxies, va la forma de lista: SearXNG los turna pedido a pedido y, si
  uno falla, el reintento sale por el siguiente.
  ```yaml
        proxies:
          all://:
            - http://USUARIO:CLAVE@HOST1:PUERTO
            - http://USUARIO:CLAVE@HOST2:PUERTO
  ```
  Sin esto, la categoría General da 0 resultados en un VPS: ver
  [General en 0 resultados en un VPS](#general-en-0-resultados-en-un-vps). La URL del proxy
  vive sólo en el panel; SearXNG no la lee de una variable de entorno.
- **Domains**: **ninguno** (no lo expongas — es el backend interno).
- **Deploy**.

### 3. Servicio `app` (Searchgirl)

**+ Service → App**, nombre `app`:

- **Source → Docker Image**: `ghcr.io/diegoparras/searchgirl:latest`
- **Environment** (mínimo + login local):
  ```
  SEARXNG_URL=http://searchgirl_searxng:8080
  SEARCHGIRL_DEFAULT_LANGUAGE=es

  # Login local (pantalla estándar Escriba). Sin usuario/clave queda ABIERTO.
  SEARCHGIRL_USER=diego
  SEARCHGIRL_PASS=<una clave larga>
  SECRET_KEY=<64 hex al azar>            # firma la cookie de sesión
  COOKIE_SECURE=1                        # Easypanel te da HTTPS

  # Opcional — modo Respuesta IA (elegí UNO):
  # ANTHROPIC_API_KEY=sk-ant-...
  # ANTHROPIC_MODEL=claude-haiku-4-5-20251001
  # ...o cualquier endpoint OpenAI-compatible:
  # LLM_BASE_URL=https://openrouter.ai/api/v1
  # LLM_MODEL=deepseek/deepseek-chat
  # LLM_API_KEY=sk-or-...

  # Opcional — Bearer para agentes (MCP/API por token, compone con el login).
  # Varios tokens con nombre; revocar uno = sacarlo de la lista y redeployar:
  # SEARCHGIRL_MCP_TOKEN=claude:<token largo>,n8n:<otro token>

  # Detrás del proxy del panel (Traefik/nginx interno de Docker): con esto el
  # rate limit distingue clientes reales en vez de ver todo como una sola IP:
  SEARCHGIRL_TRUSTED_PROXIES=172.16.0.0/12
  ```
- **Domains → Add Domain**: tu dominio (p.ej. `buscar.tu-dominio.com`), **HTTPS on**,
  puerto interno **8080**. Easypanel emite el certificado solo.
- **Deploy**.

> Si `searchgirl_searxng` no resuelve (Easypanel viejo), probá `searxng` a secas como
> hostname, o mirá el hostname que muestra la pestaña del servicio.

### 4. Verificar

```bash
curl https://buscar.tu-dominio.com/healthz          # → ok
curl https://buscar.tu-dominio.com/auth/me          # → {"mode":"local","authenticated":false,...}
```

En el navegador: aparece el login (card Escriba con ojito) → entrás con tu usuario del paso 3
→ buscás algo → en el pie de resultados dice "Resultados vía SearXNG". Si configuraste LLM,
aparece el botón **Respuesta IA** junto a los filtros.

MCP para Claude Code (si seteaste `SEARCHGIRL_MCP_TOKEN`):

```bash
claude mcp add --transport http searchgirl https://buscar.tu-dominio.com/mcp \
  --header "Authorization: Bearer <tu token>"
```

### 5. Actualizar

Easypanel → servicio `app` → **Deploy** (fuerza el pull de `latest`). Lo mismo para `searxng`
cuando quieras su imagen nueva. Cero estado que migrar: Searchgirl no tiene base de datos.

### Troubleshooting

| Síntoma | Causa y arreglo |
|---|---|
| Búsquedas fallan con "searxng returned 403" | El File Mount de `settings.yml` no está o le falta `json` en `search.formats`. Revisá la ruta exacta `/etc/searxng/settings.yml` y redeployá `searxng`. |
| "searxng unreachable" | `SEARXNG_URL` no resuelve: verificá el hostname interno (`searchgirl_searxng` vs `searxng`) y que ambos servicios estén en el MISMO proyecto. |
| El login no persiste entre deploys | Falta `SECRET_KEY`: sin ella la clave de la cookie es efímera y las sesiones mueren con el contenedor. |
| Entra sin pedir login | No están `SEARCHGIRL_USER`/`SEARCHGIRL_PASS` en el servicio `app` (o quedaron en el servicio equivocado). |
| `refusing to serve on a non-loopback address` en los logs | Estás corriendo el binario SIN auth fuera de Docker/loopback. Poné usuario+clave, token, o `SEARCHGIRL_ALLOW_INSECURE=1` si el puerto ya está firewalleado. |
| Respuesta IA no aparece | `/api/config` → `llm.available` debe ser `true`; revisá la API key y mirá los logs del servicio `app`. |
| General da 0 resultados y el pie dice "0 motores · sin respuesta: …", pero Noticias anda | Los motores generales bloquean la IP del VPS. Ver [General en 0 resultados en un VPS](#general-en-0-resultados-en-un-vps). |

### General en 0 resultados en un VPS

DuckDuckGo, Bing y Google CSE rechazan las búsquedas que llegan desde la IP de un datacenter:
responden con captcha o 403, SearXNG los marca "sin respuesta" y la categoría General queda en
0 resultados. Noticias e Imágenes siguen andando porque usan otros servicios de esos mismos
buscadores, que toleran IPs de servidor. Desde una conexión hogareña todo responde: por eso
localmente no se ve.

Para confirmarlo: Easypanel → servicio `searxng` → **Registros**, buscá `SearxEngineAccessDenied`,
`TooManyRequests` o `CAPTCHA` junto al nombre del motor.

El arreglo es el proxy residencial del paso 2. En `searxng/settings.yml` salen por la red
`residencial` los motores de General (DuckDuckGo, DuckDuckGo web, Yahoo y Google CSE) y
Google CSE de Imágenes. Wikipedia y Wikidata, que son APIs y no bloquean, salen directo y no
gastan tráfico del proxy. Si un pedido falla, porque no conecta o porque el buscador responde
403, 429 o 503, se repite una vez (`retries: 1` + `retry_on_http_error`). El reintento toma el
proxy siguiente de la lista; con uno solo que rota la IP, sale con otra IP. Sin
`retry_on_http_error`, SearXNG sólo reintenta cuando no conecta.

Después de pegar el proxy: **Deploy** del servicio `searxng`. En los registros, los pedidos de
esos motores aparecen como `searx.network.residencial`.

**Captcha aunque pase por el proxy.** Algunos buscadores, DuckDuckGo sobre todo, marcan también
IPs de pools residenciales. Ese captcha llega como una página normal, no como un 403, así que no
dispara el reintento: el motor queda "sin respuesta" en esa búsqueda y vuelve a intentar en la
siguiente, con otro proxy o con otra IP. Por eso General no depende de un solo motor:
DuckDuckGo va por dos endpoints distintos (`duckduckgo`, la versión HTML, y `duckduckgo web`, la
API que usa el navegador), y Yahoo es otro frente. Bing web está apagado: en castellano traía cosas
sin relación con la búsqueda (medido el 2026-12-23). Si un motor queda "sin
respuesta" en casi todas las búsquedas, conviene apagarlo con `disabled: true` en su entrada.

Google y Brave quedan apagados: el 2026-11-24, con SearXNG 2026.11.23, respondían 403 y 429
incluso desde una IP hogareña. Con el proxy se pueden probar poniendo `disabled: false` y
`network: residencial` en su entrada.

**Varios motores "sin respuesta" a la vez, y vuelven solos a los 3 minutos.** SearXNG no pausa el
motor que recibió el 403, sino la red por la que salió: todos los que tienen el mismo `network:`
quedan en pausa juntos. Pasó con Mojeek, que rechaza seguido y se llevaba puestos a Google CSE y
Yahoo; hoy Mojeek está apagado porque rechazaba todas las búsquedas. Si otro motor hace lo mismo,
sacale la línea `network:`: sale directo y, si lo rechazan, falla sólo él.

### Brave Search API sin pasarte de presupuesto

La API oficial de Brave suma su índice sin bloqueos, porque se paga por pedido. Para que el cupo
no se lo coma cualquiera, va como **motor privado**: SearXNG sólo lo consulta cuando el pedido
trae su token interno, y Searchgirl sólo se lo pasa a los clientes que vos elijas. Todos los
demás (la interfaz, Custodia, cualquier otro token) buscan sin Brave. Sale directo, sin proxy.

1. **Token interno.** Generá un texto largo al azar (`openssl rand -hex 24`). No es la clave de
   Brave: sólo une SearXNG con Searchgirl.
2. **Servicio `searxng`**, File Mount: descomentá la entrada `braveapi` del final y completala:
   ```yaml
     - name: braveapi
       api_key: "TU_CLAVE_DE_BRAVE"
       tokens: ["EL_TOKEN_INTERNO"]
       inactive: false
       disabled: false
   ```
   **Deploy** de `searxng`.
3. **Servicio `app`**, Environment: decí qué cliente puede usarlo, por el nombre de su token
   Bearer (el de `SEARCHGIRL_MCP_TOKEN` o la etiqueta con que lo emitiste en el panel
   Conexión; sin distinguir mayúsculas):
   ```
   SEARCHGIRL_SEARXNG_TOKENS=secretaria:EL_TOKEN_INTERNO
   ```
   **Deploy** de `app`. Para sumar otro cliente: `secretaria:EL_TOKEN_INTERNO,otro:EL_TOKEN_INTERNO`.

Sin la variable del paso 3, nadie usa Brave: si se olvida, no se gasta nada.

**Cómo verificarlo.** Los registros de `searxng` no sirven para esto: sólo anotan los motores que
fallan. Los de `app` sí: cada búsqueda que llega a SearXNG deja una línea con quién buscó, si fue
con motores privados, qué motores trajeron resultados (y en cuántos) y cuáles fallaron. La
consulta no se anota. Una búsqueda de SecretarIA con Brave andando se ve así:

```
searchgirl: busqueda cliente=secretaria privados=si categoria=general pagina=1 resultados=20 motores=braveapi:20,duckduckgo:7 fallaron=-
```

- `privados=no` con `cliente=secretaria`: el nombre en `SEARCHGIRL_SEARXNG_TOKENS` no coincide con
  el del token Bearer.
- `privados=si` sin `braveapi` en `motores` ni en `fallaron`: el token interno no coincide con el
  del File Mount, o `searxng` no se redeployó.
- `braveapi` en `fallaron`: la clave de Brave, el plan o el tope; el motivo está en los registros
  de `searxng`.
- `cliente=-`: búsqueda desde la interfaz (sin token Bearer).

Las búsquedas que salen de la caché (5 minutos) no llegan a SearXNG ni a Brave, y no dejan línea.

**Cuánto gasta.** Cada búsqueda de General de ese cliente es 1 pedido (20 resultados) y cada
página más, otro. Las otras categorías no la usan.

**Qué plan usar.** En el panel de Brave (api-dashboard.search.brave.com):

- **Plan Free**: 2000 pedidos por mes y 1 por segundo, sin costo. Es el primero que conviene.
  El cupo es uno solo para todas las claves de ese plan: si otra app ya usa una clave del Free,
  comparten los 2000. Mirá el consumo en **Usage limits** antes de sumar Searchgirl.
- **Plan Search**: se cobra por cada 1000 pedidos e incluye un crédito mensual gratis. Si lo usás,
  en **Usage limits** poné un tope mensual en dólares en ese plan: es la única garantía real de
  no pasarte, porque la corta Brave.

**Qué pasa al llegar al tope.** Brave rechaza los pedidos, SearXNG marca `braveapi` "sin
respuesta" y General sigue con los otros motores. No se rompe nada; vuelve el mes siguiente.

### Memoria en Postgres

La memoria guarda lo que traen los buscadores (búsqueda, resultados, puesto, motores y el día)
para que no se pierda aunque un buscador deje de responder. **Nunca guarda quién buscó.** Es
opcional: sin la variable, Searchgirl funciona igual.

1. **Servicio `postgres`** en el mismo proyecto: **+ Service → Postgres** (la plantilla de
   Easypanel, versión 17 o más nueva). Anotá la **Internal Connection URL** que muestra.
2. **Servicio `app`**, Environment:
   ```
   SEARCHGIRL_DATABASE_URL=postgres://USUARIO:CLAVE@PROYECTO_postgres:5432/BASE?sslmode=disable
   ```
   (la URL interna del paso 1). **Deploy** de `app`.
3. **Verificar**: en los registros de `app` tiene que aparecer
   `searchgirl: memoria activa (olvida a los 180 días)`. Si dice `la base no responde`, revisá la
   URL: Searchgirl sigue buscando igual y reintenta cada 30 segundos.

Un cliente puede pedir que una búsqueda no quede guardada: `memoria=no` en la API o
`no_guardar: true` en la herramienta MCP de búsqueda.

### Probar motores nuevos

`searxng/prueba-motores.yml` carga motores nuevos **apagados**: no entran en ninguna búsqueda
normal, sólo cuando el banco los pide por nombre. Cada uno va directo y por WARP
(`<nombre> warp`), para ver cuál de las dos salidas anda.

1. **Servicio `searxng`**, File Mount del `settings.yml`: copiá el bloque de
   `searxng/prueba-motores.yml` (desde `- name: startpage` hasta el final) y pegalo al final de
   la lista `engines:`, con la misma sangría que los otros motores. **Deploy** de `searxng`.
2. **Verificar**: los registros de `searxng` no tienen que decir `ambiguous shortcut` ni
   `can't register engine` para estos motores, y las búsquedas de la página tienen que seguir
   mostrando los mismos motores de siempre.
3. Probar cada uno con el banco: `searchgirl eval -motores "baidu warp" -solo -tipos chino`.
4. Para sacarlo, borrás el bloque y deployás `searxng`.

Los motores de otro idioma se filtran por nombre, y el nombre cubre sus variantes: `baidu`
apaga también `baidu warp` en las búsquedas que no son en chino. Si cambiás
`SEARCHGIRL_MOTORES_IDIOMA`, poné la lista **entera**: reemplaza a la de fábrica, no se le suma.
Por ejemplo, para agregar un motor chino nuevo:
`zh:baidu,sogou,360search,quark,nuevo;ru:yandex;ko:naver;cs:seznam`.

### Prender los motores nuevos

`searxng/motores-nuevos.yml` tiene los motores que pasaron la prueba del 2026-12-22: Mwmbl en
General, y 360 (chino), Yandex (ruso), Naver (coreano) y Seznam (checo), todos directo. El
`searxng/settings.yml` del repo ya los trae. t-online y Quark pasaron la prueba pero en
producción no anduvieron, y quedaron afuera (el porqué está en el bloque).

1. **Servicio `searxng`**, File Mount del `settings.yml`: borrá el bloque de prueba si está
   (desde `- name: startpage` hasta `- name: yep warp` y sus líneas). Pegá el de
   `searxng/motores-nuevos.yml` (desde `- name: mwmbl` hasta el final) al final de la lista
   `engines:`, con la misma sangría. **Deploy** de `searxng`.
2. **Reiniciar `searchgirl`**: guarda la lista de motores de SearXNG por una hora, y hasta
   entonces no ve los nuevos ni los apaga por idioma.
3. **Verificar**: los registros de `searxng` no muestran errores nuevos, y en una búsqueda en
   castellano ningún resultado viene de Yandex, Naver, Seznam ni 360.

### Orden de los resultados

No hay nada que configurar: `orden=familias` y `orden=modelo` andan con los valores de fábrica.
`orden=modelo` usa el modelo de la Respuesta IA (el que figura en "Modelo IA" o en
`LLM_BASE_URL`+`LLM_MODEL`). **Si hay `ANTHROPIC_API_KEY`, ese modelo es Claude y cada
reordenamiento se paga.** Para cambiar qué motores comparten índice: `SEARCHGIRL_FAMILIAS`
(lista entera, como `SEARCHGIRL_MOTORES_IDIOMA`); para el tiempo máximo del modelo:
`SEARCHGIRL_ORDEN_TIMEOUT`.

### Buscar en el mundo

No hay nada que configurar: usa el mismo modelo que la Respuesta IA y los motores por idioma que
ya están prendidos (`SEARCHGIRL_MOTORES_IDIOMA`). Sin modelo, la página no muestra el selector
"Mundo" y la API devuelve la búsqueda de siempre con `meta.aviso_mundo`. **Si hay
`ANTHROPIC_API_KEY`, cada búsqueda con mundo se paga.** Cada idioma suma una búsqueda al ritmo:
con 4 idiomas y el ritmo de 3 s, la página ocupa unos 12 s de fila por búsqueda. Para cambiar
los idiomas de fábrica: `SEARCHGIRL_MUNDO_IDIOMAS`; para el tope: `SEARCHGIRL_MUNDO_TIMEOUT`
(menos que el corte del servidor, 120 s). Con un modelo local chico y 4 idiomas, los títulos de
afuera pueden tardar más de un minuto y algunos pueden quedar sin traducir: el aviso lo dice.

### Banco de prueba

`searchgirl eval` mide la calidad: corre 70 búsquedas fijas contra la API y dice en qué puesto
aparece la respuesta correcta. Se corre desde cualquier máquina con el binario y un token de la
API (ver `eval/README.md`). Para medir también Brave, el token tiene que figurar en
`SEARCHGIRL_SEARXNG_TOKENS` (por ejemplo `banco-brave:EL_TOKEN_INTERNO`); cada corrida gasta
unas 70 consultas.

---

## Otros paneles / VPS pelado

- **Dokploy / Coolify / Portainer**: los tres aceptan Docker Compose — pegá el
  [`docker-compose.yml`](docker-compose.yml) del repo tal cual (ya monta `searxng/` y no
  expone el motor), definí en el panel las mismas env del paso 3 y poné su reverse proxy
  delante del puerto 8089 con HTTPS (`COOKIE_SECURE=1`).
- **VPS pelado**:
  ```bash
  git clone https://github.com/diegoparras/searchgirl && cd searchgirl
  printf 'SEARCHGIRL_USER=diego\nSEARCHGIRL_PASS=%s\nSECRET_KEY=%s\nSEARXNG_SECRET=%s\n' \
    "$(openssl rand -hex 16)" "$(openssl rand -hex 32)" "$(openssl rand -hex 32)" > .env
  cat .env                     # guardá la clave generada
  docker compose up -d
  ```
  y un Caddy/nginx adelante para TLS (después: `COOKIE_SECURE=1` en `.env` y `docker compose up -d`).

## Federación con Lockatus en Easypanel

En vez del login local del paso 3, Searchgirl puede usar **SSO con Lockatus** (login único de
la Suite Escriba). En producción es incluso más simple que en local: cada servicio tiene su
dominio HTTPS real, así que no hace falta el truco de `host.docker.internal` — la URL pública
de Lockatus resuelve igual desde el navegador (front-channel) y desde el contenedor de
Searchgirl (back-channel, para validar los tokens).

### Prerequisito: Lockatus accesible por HTTPS

Lockatus tiene que estar desplegado con su propio dominio (p.ej. `https://auth.tu-dominio.com`),
su Postgres, y `LOCKATUS_ISSUER` = ese mismo dominio público. Ver el `DEPLOY.md` de Lockatus
(imagen `ghcr.io/diegoparras/lockatus:latest`). **Ese dominio es el que va en `LOCKATUS_ISSUER`
de Searchgirl** — sin `https` accesible no hay federación.

### 1. Registrar Searchgirl como cliente en Lockatus

En el admin de Lockatus (o por API), declará la app y su redirect_uri **exacto**:

- **slug**: `searchgirl`
- **redirect_uri**: `https://buscar.tu-dominio.com/auth/callback` (tu dominio de Searchgirl + `/auth/callback`)
- **roles**: `admin`, `usuario`

Por API (con la cookie de admin del hub):
```bash
curl -X PUT https://auth.tu-dominio.com/api/admin/apps/searchgirl \
  -H "Content-Type: application/json" -b cookies.txt \
  -d '{"name":"Searchgirl","roles":["admin","usuario"],
       "redirect_uris":["https://buscar.tu-dominio.com/auth/callback"]}'
```
Después, **asignale un rol** a tu usuario para la app `searchgirl` en la matriz de accesos del
hub (sin rol = `access_denied` al entrar).

### 2. Servicio `app` con `AUTH_MODE=federado`

Igual que el paso 3 de arriba, pero cambiás el bloque de auth. **No pongas `SEARCHGIRL_USER`/
`SEARCHGIRL_PASS`** — en federado se ignoran (el contrato de la suite prohíbe login local junto
al SSO):

```
SEARXNG_URL=http://searchgirl_searxng:8080
SEARCHGIRL_DEFAULT_LANGUAGE=es

# Federación Lockatus (cliente público + PKCE, sin secret):
AUTH_MODE=federado
LOCKATUS_ISSUER=https://auth.tu-dominio.com
LOCKATUS_CLIENT_ID=searchgirl
LOCKATUS_REDIRECT_URI=https://buscar.tu-dominio.com/auth/callback
SECRET_KEY=<64 hex al azar>            # firma la cookie de sesión local
COOKIE_SECURE=1                        # HTTPS del panel
SEARCHGIRL_TRUSTED_PROXIES=172.16.0.0/12

# Opcional — Respuesta IA (ver más abajo), y token Bearer para agentes:
# LLM_BASE_URL=... / ANTHROPIC_API_KEY=... / SEARCHGIRL_MCP_TOKEN=claude:<token>
```

El token Bearer (`SEARCHGIRL_MCP_TOKEN`) **compone** con la federación: los humanos entran por
Lockatus, los agentes (MCP/API) usan el token. Útil para conectar Claude Code sin pasar por SSO.

### 3. Verificar el SSO

```bash
curl https://buscar.tu-dominio.com/auth/me     # → {"mode":"federated","authenticated":false,...}
```
En el navegador: la card de login muestra **solo** "Entrar con Lockatus" → te lleva al hub →
volvés autenticado. `/auth/me` pasa a `authenticated:true` con tu email y rol.

> **El `redirect_uri` debe coincidir carácter por carácter** en tres lugares: el registro en
> Lockatus, la env `LOCKATUS_REDIRECT_URI`, y el dominio real de Searchgirl. Un `/` de más o
> `http` vs `https` = `redirect_uri mismatch`.

---

## Respuesta IA: elegí el modelo desde la UI

El modo "Respuesta IA" (síntesis con citas) es opcional. La forma cómoda de configurarlo es
**desde la propia UI**: entrás como admin, menú ⋮ → **Modelo IA**, elegís un preset (Ollama /
OpenRouter), "cargar modelos", elegís uno y guardás. La elección persiste si el servicio tiene
un **volumen `/config`** (ya viene en el compose; en Easypanel: servicio `app` → **Mounts →
Volume**, mount path `/config`). Sin ese volumen, la elección se pierde al reiniciar.

Presets y a qué apuntan:
- **Ollama** → `http://ollama:11434/v1` (si Ollama corre como servicio en el **mismo proyecto**
  de Easypanel; ajustá el hostname al de tu servicio Ollama). Sin API key.
- **OpenRouter** → `https://openrouter.ai/api/v1` + tu API key. Los modelos se listan solos.

También podés fijarlo por env vars (útil para arrancar ya configurado, sin tocar la UI); lo que
guardes desde la UI tiene prioridad sobre las env:
```
# OpenRouter:
LLM_BASE_URL=https://openrouter.ai/api/v1
LLM_MODEL=deepseek/deepseek-chat
LLM_API_KEY=sk-or-...
# ...o Ollama (servicio en el mismo proyecto):
LLM_BASE_URL=http://ollama:11434/v1
LLM_MODEL=qwen2.5:7b
```

Sin ningún modelo (ni UI ni env), Searchgirl anda igual — solo no aparece el botón Respuesta IA.
El panel "Modelo IA" solo lo ve un admin; el resto de los usuarios solo busca.

---

## Modo suite local (docker-compose)

Si corrés toda la Suite Escriba en una máquina, no uses esta guía: Searchgirl ya entra por el
`docker-compose.suite.yml` con `AUTH_MODE=federado` contra el Lockatus local
(`host.docker.internal:8081`). Ver la sección "Modo suite" del [README](README.md).
