# Searchgirl — Buscar en el mundo (etapa 4 del camión)

Diseño aprobado por partes en la conversación del 2026-12-22. Parte del diseño general
`2026-12-22-searchgirl-camion-design.md` (sección 4).

## Para qué

Hoy Searchgirl busca en el idioma en que se escribe. Lo que sólo existe en otro idioma no
aparece: en el banco hay tres búsquedas en castellano que apuntan a sitios de afuera (Zhihu,
Taobao, Habr) y no los encuentran. El caso que más importa es Custodia: las copias de
Jazmín Chebar fabricadas en China probablemente se publiquen en chino.

Buscar en el mundo: escribís en castellano, Searchgirl traduce la búsqueda a otros idiomas,
consulta los motores de cada idioma, traduce de vuelta títulos y resúmenes y los mezcla con
los resultados de siempre, marcando el idioma de origen.

## Objetivos

- Parámetro `mundo` en la búsqueda de siempre (API y MCP), con la lista de idiomas.
- Lista de fábrica configurable: inglés, chino, ruso y coreano.
- Resultados traducidos al castellano de fábrica; un parámetro para recibirlos en su idioma
  original (más rápido: Custodia sólo quiere los enlaces).
- En la página: casillas de idiomas al lado del buscador; los de afuera llegan después y se
  suman a la lista cuando se toca un aviso.
- Medido con el banco.

## No objetivos

- Buscar en el mundo en la página 2 en adelante, en Imágenes o en Videos.
- Un modelo pago por idioma (Haiku, GPT Luna). Se decide después de medir cómo traduce el
  local; la configuración queda para cuando haga falta.
- Traducir el contenido de las páginas (`url_read`).
- La Respuesta IA no usa el mundo.

## Lo que haría que esto fracase aunque ande

- Que la búsqueda normal se haga más lenta. Sin `mundo` todo sigue igual.
- Que se traduzcan marcas o nombres propios ("Jazmín Chebar" tiene que quedar igual).
- Que se guarde quién buscó (regla de siempre: la memoria no guarda cliente, IP ni hora).
- Una ráfaga contra los buscadores: cada idioma es una búsqueda más y pasa por el ritmo.

## Decisiones tomadas

| Tema | Decisión | Quién |
|---|---|---|
| Idiomas | Lista de fábrica `en,zh,ru,ko` (`SEARCHGIRL_MUNDO_IDIOMAS`); cada búsqueda puede pedir otra | Diego |
| Traducción de resultados | De fábrica traducidos; `mundo_original=1` los entrega sin traducir | Diego |
| Página | Casillas de idiomas; los de afuera llegan después y se mezclan por puntaje al tocar el aviso "Llegaron N resultados de afuera · tocá para sumarlos"; la lista no se mueve sola | Diego |
| Forma | Un parámetro en la búsqueda de siempre (no un trabajo en segundo plano) | Diego |
| Modelo | El mismo de la Respuesta IA (local, gratis) | Diego |
| Ritmo | Las búsquedas de cada idioma pasan por el ritmo; no se saltea | Claude |
| Motores privados | Las búsquedas de afuera no usan los motores con clave (Brave API): cuatro búsquedas pagas más por cada búsqueda sorpresa en la cuenta | Claude |
| `engines` y `solo_motores` | Valen para la búsqueda de base; las de afuera usan los motores de la categoría en ese idioma | Claude |
| Dónde se guardan las traducciones | Caché en memoria del proceso por ahora; en Postgres cuando llegue la memoria completa (etapa 5). Cambia lo escrito en el diseño general | Claude |
| Categorías en la página | Sólo General | Claude |

## Enfoques considerados

1. **Un parámetro en la búsqueda de siempre** (elegido). Searchgirl hace todo en un pedido; la
   página hace dos (el normal y otro sólo con los de afuera). Reusa caché, memoria y banco.
2. **Un trabajo en segundo plano** con número de trabajo y consultas repetidas. No deja
   conexiones abiertas, pero cada cliente tiene que aprender a preguntar de nuevo.
   Descartado: más complicado para SecretarIA y Custodia sin ganar nada hoy.
3. **Traducir sólo la búsqueda** y entregar los resultados sin traducir. Descartado: va
   contra la decisión de traducir de fábrica.

## Cómo funciona

**Parámetros** (API `/api/search` y herramienta `search` del MCP):

- `mundo`: lista de códigos separados por coma (`zh,en`), o `1` para la lista de fábrica.
  Vacío = sin mundo (como hoy). Un código desconocido es error 400. Códigos conocidos: `en`,
  `zh`, `ru`, `ko`, `ja`, `cs`, `de`, `fr`, `pt`, `it` (cada uno con su nombre en castellano
  para el pedido al modelo y la etiqueta de la página). Si un idioma pedido es el mismo de la
  búsqueda, se saltea.
- `mundo_original=1`: los resultados de afuera vuelven en su idioma, sin traducir.
- `solo_mundo=1`: devuelve sólo los de afuera, sin hacer la búsqueda de base (lo usa la
  página en su segundo pedido). Sin `mundo`, es error 400.
- Sólo página 1. En otras páginas `mundo` se ignora y `meta.aviso_mundo` lo dice.

**Pasos de una búsqueda con mundo:**

1. La búsqueda de base, como siempre (salvo `solo_mundo`).
2. Traducir la búsqueda a todos los idiomas pedidos en **un solo pedido** al modelo.
   - Se le pide que no traduzca marcas ni nombres propios.
   - Después se revisa: las palabras protegidas (las que empiezan con mayúscula fuera del
     comienzo y lo que va entre comillas) tienen que seguir en la traducción. Si alguna
     falta, se agrega al final.
3. Por cada idioma, una búsqueda en SearXNG con la traducción, la misma categoría y ese
   idioma. Pasa por el ritmo. Si el ritmo diría "ocupado", se saltea ese idioma con aviso.
   Las búsquedas van de a una, en orden.
4. Se toman los primeros 20 de cada idioma. Se descartan los que ya están en la búsqueda de
   base (misma dirección). Con `solo_mundo` no hay base: descarta los repetidos la página. Entre
   idiomas, si la misma dirección vuelve dos veces, queda la primera.
5. Salvo `mundo_original`, se traducen títulos y resúmenes de cada idioma en **un pedido por
   idioma** (resúmenes recortados a 200 caracteres). Si una línea de la respuesta no se
   puede leer, ese resultado queda en su idioma original.
6. Se mezclan con los de base por puntaje de SearXNG (orden estable) y se renumeran. Si la
   búsqueda pidió `orden`, se aplica a la base antes de mezclar; los de afuera no se reordenan.

**Lo que trae cada resultado de afuera** (campos nuevos, vacíos en los de siempre):
`idioma` (código), `titulo_original` y `resumen_original`. Con traducción, `title` y
`content` vienen en castellano; con `mundo_original`, vienen en su idioma y los campos
`_original` quedan vacíos.

**Meta:** `meta.mundo` lista los idiomas que se consultaron; `meta.aviso_mundo` explica lo que
no se pudo hacer ("sin modelo configurado", "el modelo tardó más de 2m0s", "chino: no se
pudo traducir la búsqueda", "ruso: el ritmo estaba ocupado", ...). Una respuesta con aviso no
se guarda en la caché, para que la próxima vez se reintente.

**Tiempo:** `SEARCHGIRL_MUNDO_TIMEOUT` (fábrica 2 minutos) para todo el mundo de una búsqueda.
Si se pasa, vuelve lo que haya llegado, con aviso. La búsqueda de base nunca espera al mundo
más que eso.

**Caché:** la clave de la búsqueda suma `mundo`, `mundo_original` y `solo_mundo`. Las
traducciones (de búsquedas y de resultados, por texto e idioma) van a una caché aparte en
memoria, así una búsqueda repetida no vuelve a pedirle al modelo lo mismo.

**Memoria:** cada búsqueda de afuera se guarda como una búsqueda más, con su texto traducido
y su idioma, y los resultados en su idioma original. Nunca quién buscó.

**MCP:** la herramienta `search` suma `mundo` (lista o "1"), `mundo_original` y muestra en el
texto el idioma de cada resultado de afuera y el aviso si lo hay.

**Página (sólo General, página 1):**

- Casillas "inglés · chino · ruso · coreano" al lado del buscador, con la lista de fábrica
  que da `/api/config`; la elección se recuerda en el navegador. Sin ninguna marcada, no hay
  segundo pedido.
- Primero el pedido normal, como hoy. Después, el pedido con `solo_mundo=1`.
- Cuando llega: el aviso "Llegaron N resultados de afuera · tocá para sumarlos". Al tocarlo,
  se intercalan por puntaje sin repetir direcciones. Cada uno lleva la etiqueta del idioma y
  el título original abajo, en gris.
- Si el segundo pedido trae aviso, se muestra en el pie de los resultados, como hoy se
  muestran los motores que no respondieron.
- Una búsqueda nueva descarta un segundo pedido que todavía no volvió.

**Banco:** `searchgirl eval -mundo en,zh,ru,ko` (también `-mundo 1`) manda `mundo` en cada
búsqueda; el reporte lo anota y suma cuánto tardó. Se mide con los casos de tipo `mundo`.

## Cómo se decide si sirve

- Correr el banco completo sin mundo y con `-mundo 1`.
- Sirve si los casos de tipo `mundo` mejoran (top 10) y los 56 de siempre no empeoran en
  top 3 ni MRR. Si empeoran, la mezcla en la API pasa a poner los de afuera después de los
  10 primeros de base (la página no cambia: ahí mezcla quien toca el aviso).
- Calidad de la traducción: revisar a mano 20 títulos traducidos por idioma y anotar cuántos
  se entienden. Si un idioma queda flojo, se propone el modelo pago para ese idioma.
- Se anota el tiempo con mundo.

## Lo que queda a criterio de quien construye

- El código de idioma que se le pasa a SearXNG para cada idioma (`zh` o `zh-CN`, etc.).
- El formato exacto de los pedidos al modelo y cómo se leen sus respuestas (que tolere
  modelos chicos).
- El vencimiento de la caché de traducciones.
- Nombres internos.
