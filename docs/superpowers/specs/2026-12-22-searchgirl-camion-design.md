# Searchgirl "camión": muchos motores, buen orden y memoria

Fecha: 2026-12-22. Estado: diseño para aprobar.

## Por qué

Searchgirl no tiene que depender de ningún buscador. DuckDuckGo ya está bloqueado y
Google CSE deja de buscar en toda la web el 1 de enero de 2027. La idea es la de
Copérnico (el metabuscador de los 2000): preguntar a muchos buscadores a la vez,
juntar todo en una sola lista y, además, no olvidarse de lo que ya se encontró.

"Camión" quiere decir **útil y con resultados**, no muchas réplicas: cada instalación
de Searchgirl es una sola instancia en el servidor de quien la instala. Hoy la usan
los servicios de Diego (la página, SecretarIA, Custodia).

## Qué es calidad

Una búsqueda es buena cuando **lo que se busca aparece en los primeros resultados**.
Importa el orden, no la cantidad. Todo cambio de motores, de orden o de traducción se
mide contra un banco de prueba y se queda sólo si mejora.

## Objetivos

- Muchos motores: chinos, rusos, coreanos, checos e independientes, además de los
  actuales, cada uno usado cuando sirve.
- Buen orden: lo correcto en los primeros puestos.
- Buscar en el mundo: traducir la búsqueda, consultar motores en otros idiomas y
  traducir los resultados al castellano, con el modelo local (gratis).
- Memoria: guardar lo que traen los buscadores, saber si sigue vigente y responder
  "qué cambió desde tal día".

## Lo que NO se hace

- Un índice propio de toda la web.
- Varias réplicas de Searchgirl a la vez (la caché y el ritmo siguen en memoria).
- Intermediarios pagos para Google (Bright Data, SerpApi): Diego no confía en ellos.
- Seguimiento con dueño dentro de Searchgirl: lo lleva cada cliente.

## Lo que haría que esto fracase aunque ande

- **Guardar quién buscó.** La memoria nunca guarda usuario, IP, cliente, hora ni
  cuántas veces se buscó algo. Sólo el día.
- Más motores que empeoran el orden (ruido, resultados en idiomas que no se leen).
- Buscar en el mundo que hace más lenta la búsqueda normal.
- Que una instalación nueva no arranque sin Postgres o Meilisearch: la memoria es
  opcional; sin base, Searchgirl funciona como hoy.

## Decisiones tomadas

| Tema | Decisión | Quién |
|---|---|---|
| Base | Postgres guarda la verdad; Meilisearch es el índice para buscar en la memoria y se reconstruye desde Postgres | Diego |
| Seguimiento | Lo lleva cada cliente; Searchgirl responde "qué cambió desde tal día" sin saber quién pregunta | Diego |
| Vigencia | Un resultado está vigente si la página sigue mostrando lo mismo (no sólo si abre) | Diego |
| Traducción | Modelo local siempre; Haiku 5.5 o GPT Luna como opción por idioma si el local traduce mal; Sonnet descartado por costo | Diego |
| Buscar en el mundo | Prendido en la página (los resultados de afuera llegan después); por la API, a elección de cada cliente | Diego |
| Banco de prueba | Lo arma Claude | Diego |
| Olvido | Búsquedas que nadie repite y resultados no vigentes se borran a los 180 días (configurable) | Claude |
| Orden de trabajo | 1 banco + guardado mínimo, 2 motores, 3 orden, 4 mundo, 5 memoria completa | Diego |

## Enfoques considerados para la base

1. SQLite adentro del binario: lo más simple, una sola pieza. Descartado: Diego quiere
   que crezca sin techo.
2. **Postgres + Meilisearch** (elegido): Postgres como verdad, Meilisearch como
   vidriera rápida con tolerancia a errores de tipeo.
3. Sólo Postgres con búsqueda de texto: una pieza menos, pero peor para buscar.

## Etapas

### 1. Banco de prueba y guardado mínimo (este diseño lo detalla)

**Banco de prueba.**
- Archivo `eval/banco.json` con unas 40 búsquedas: para llegar a un sitio, datos
  concretos, Argentina local, productos y reventa (estilo Custodia), técnicas,
  noticias, en inglés, y algunas cuya respuesta sólo existe en chino o ruso.
- Cada búsqueda lleva la categoría y la lista de **dominios o prefijos de URL
  aceptables**. Así el juicio es fijo y repetible, sin modelo que juzgue. (Cambio
  respecto de lo conversado: el juez con modelo local queda para cuando haga falta.)
- Comando `searchgirl eval -base URL -token-file ARCHIVO [-banco eval/banco.json]`:
  corre el banco contra una Searchgirl por la API y escribe un reporte en
  `eval/resultados/AAAA-MM-DD-<etiqueta>.json` más un resumen en pantalla.
- Medidas: % de búsquedas con un aceptable en el top 3 y en el top 10; promedio de
  1/puesto del primer aceptable; por motor (con el campo `engines` de cada
  resultado): cuántos aceptables aportó, cuántos sólo él, y fallas.
- Medición inicial contra producción **antes del 1 de enero**, con Google CSE vivo,
  y otra después del corte.
- La caché de Searchgirl vive en memoria y se borra con cada deploy, así que cada
  medición después de un cambio de configuración arranca limpia. Dos corridas
  seguidas sin deploy en el medio miden la caché, no los motores.

**Guardado mínimo en Postgres.**
- Variable `SEARCHGIRL_DATABASE_URL`. Vacía: no se guarda nada (como hoy).
- Driver Go puro (pgx). Migraciones embebidas en el binario, aplicadas al arrancar.
- Tablas (borrador):
  - `busquedas`: consulta normalizada, categoría, idioma, página.
  - `resultados`: URL normalizada (clave), título, resumen, primer día y último día
    en que algún motor lo trajo.
  - `apariciones`: búsqueda, resultado, día, puesto, motores. Una fila por
    búsqueda + resultado + día: repetir la misma búsqueda el mismo día no suma filas.
- Nunca se guarda: cliente, token, usuario, IP, hora, contador de búsquedas.
- Se guarda después de una búsqueda real exitosa (no las de caché ni las fallidas).
  La escritura va por una cola en segundo plano: si Postgres está lento o caído, la
  búsqueda no espera; lo que no entra se descarta y el log lo dice.
- Olvido: una vez por día se borran apariciones de más de 180 días y lo que quede
  huérfano. Variable `SEARCHGIRL_MEMORIA_DIAS` (por defecto 180).

**Lo que hace Diego.**
- Crear el servicio Postgres en EasyPanel (proyecto `escriba`) y cargar
  `SEARCHGIRL_DATABASE_URL` en el entorno de searchgirl.
- Crear en Searchgirl dos tokens:
  - `banco`: sin Brave (no va en `SEARCHGIRL_SEARXNG_TOKENS`). Es el de todos los
    días y no cuesta nada.
  - `banco-brave`: con Brave (agregar `banco-brave:` con el mismo token de SearXNG en
    `SEARCHGIRL_SEARXNG_TOKENS`). Cada corrida gasta unas 40 consultas de Brave (unos
    20 centavos de dólar), así que se usa sólo en tres momentos: la medición inicial
    antes del 1 de enero, la de después del corte de Google y la final de cada etapa.
- Dejar los dos tokens en archivos locales; Claude los usa sin leerlos en el chat.

### 2. Motores nuevos

Configuración de SearXNG. Motores con índice propio por idioma: Baidu, Sogou, 360,
Quark (chino); Yandex (ruso); Naver (coreano); Seznam (checo); independientes:
Mojeek, Marginalia, Mwmbl, YaCy, Wiby, Yep. Puertas gratis a Google para probar:
Startpage, GMX, t-online. Los motores de otro idioma entran sólo si la búsqueda está
en ese idioma o por la etapa 4. Cada motor se queda si el banco mejora.

### 3. Mejor orden

- Contar coincidencias por **familia** de índice (Google, Bing, Brave, Yandex, Baidu,
  independientes), no por motor: DuckDuckGo + Yahoo + Bing son una sola opinión.
- Reordenar los primeros 20 con el modelo local. Se queda si el banco mejora.

### 4. Buscar en el mundo

Traducir la búsqueda a los idiomas elegidos (sin traducir marcas ni nombres propios),
consultar los motores de cada idioma, traducir títulos y resúmenes en un pedido por
idioma, guardar las traducciones en la memoria y mezclar en la lista marcando el
idioma de origen. En la página llegan después de los resultados en castellano.

### 5. Memoria completa

Meilisearch como índice de la memoria; huella del contenido de cada página;
verificación de vigencia (incluye páginas que abren pero dicen "Publicación
finalizada"); consulta "qué cambió en esta búsqueda desde tal día"; la memoria como
un motor más cuando los buscadores no traen algo que ya se conocía.

## Lo que queda a criterio de quien construye

- Nombres exactos de tablas y columnas; normalización de URL (minúsculas en el
  dominio, sin fragmento; parámetros de seguimiento a criterio).
- Formato exacto del reporte del banco.
- Las 40 búsquedas concretas y sus dominios aceptables.
