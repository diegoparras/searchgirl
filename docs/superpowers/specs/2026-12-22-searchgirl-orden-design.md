# Searchgirl etapa 3: mejor orden

Fecha: 2026-12-22. Estado: diseño para aprobar. Es la etapa 3 de
`2026-12-22-searchgirl-camion-design.md`.

## Por qué

Una búsqueda es buena cuando lo que se busca aparece en los primeros resultados. Hoy
el orden es el de SearXNG: cada motor que trae un resultado le suma puntos. DuckDuckGo,
Yahoo y Bing usan el mismo índice, así que un resultado de Bing vale tres votos y uno
que coinciden Google y Mojeek, dos. Contar por familia de índice corrige eso. Además,
un cliente que puede esperar (SecretarIA, Custodia, un agente por MCP) puede pedir que
el modelo local reordene los primeros 20.

## Objetivos

- El puntaje cuenta familias de índice, no motores.
- Un cliente de la API o del MCP puede pedir que el modelo reordene los primeros 20.
- El banco mide los tres órdenes y tiene casos donde el orden importa.
- Cada parte queda prendida sólo si el banco mejora.

## Lo que NO se hace

- La página no usa el modelo para ordenar (decisión de Diego: opción 1).
- No se cambian pesos en SearXNG.
- No se reordena más allá del puesto 20 ni en páginas siguientes a la primera.

## Lo que haría que esto fracase aunque ande

- Que la búsqueda normal se haga más lenta. El orden por familia no llama a nada
  externo; el modelo sólo corre cuando el cliente lo pide.
- Que un fallo del modelo deje al cliente sin resultados. Si el modelo falla, tarda
  de más o contesta algo que no se entiende, la respuesta sale con el orden por
  familia y lo avisa.
- Que el reordenamiento cueste plata sin que nadie lo decida: usa el modelo que esté
  configurado en Searchgirl (hoy Ollama, `qwen3-vl:4b-instruct`, gratis). Si se
  configura Claude, cada reordenamiento se paga; el README lo dice.

## Enfoques considerados para contar por familia

1. **Recalcular el puntaje en Searchgirl** (elegido): puntaje nuevo = puntaje de
   SearXNG ÷ cantidad de motores × cantidad de familias. Un resultado que trajeron
   Bing, DuckDuckGo y Yahoo (una familia) queda con un tercio; uno de Google y Mojeek
   (dos familias) queda igual.
2. Bajar pesos en SearXNG: descartado. SearXNG multiplica los pesos de todos los
   motores que trajeron el resultado, así que bajar el de Yahoo castiga también a los
   resultados donde Yahoo coincide con Google.
3. Recalcular desde el puesto de cada motor: descartado. SearXNG da la lista de
   puestos y la de motores, pero no cuál puesto es de cuál motor.

## Diseño

### Familias

- Variable `SEARCHGIRL_FAMILIAS`, mismo formato que `SEARCHGIRL_MOTORES_IDIOMA`:
  `familia:motor,motor;familia:motor`. Reemplaza entera a la de fábrica; `-` = cada
  motor es su propia familia (equivale al orden de hoy salvo el redondeo).
- De fábrica: `google:google,startpage;bing:bing,duckduckgo,yahoo;brave:brave,braveapi`.
- Un nombre cubre sus variantes, igual que en idiomas: `google` cubre `google cse`,
  `google cse images` y `google news`; `bing` cubre `bing news`; `duckduckgo` cubre
  `duckduckgo web`. Para Brave, además, `brave.news` y similares (nombre que empieza
  con `brave.`).
- Un motor que no está en ninguna familia es su propia familia (Mojeek, Mwmbl, Seznam,
  Naver, 360, Yandex, Wikipedia...).

### Parámetro `orden`

- API: `orden=searxng|familias|modelo`. MCP: el mismo campo en la herramienta
  `search`. Sin el parámetro, rige el de fábrica.
- De fábrica: `searxng` hasta que el banco decida; si `familias` gana, pasa a ser el
  de fábrica en un cambio aparte (sin variable nueva).
- `modelo` = familias + el modelo reordena los primeros 20 de la página 1. En la
  página 2 en adelante, `modelo` se comporta como `familias`.
- La respuesta dice en `meta.orden` qué orden se aplicó de verdad. Si se pidió
  `modelo` y no se pudo, `meta.orden` es `familias` y `meta.aviso_orden` dice por qué
  (sin modelo configurado, tardó de más, respuesta ilegible).
- Un valor desconocido de `orden` responde 400.
- La caché distingue el orden: va en la clave. Un reordenamiento por modelo exitoso
  queda en la caché como cualquier búsqueda; uno fallido no (para que la próxima vez
  se reintente).
- La página y la Respuesta IA no mandan `orden`: usan el de fábrica. Si `familias`
  pasa a ser el de fábrica, la página lo aprovecha sin cambios.
- Después de reordenar se renumeran los puestos (`rank`).
- El orden por familia también se aplica con `solo_motores` (con un solo motor no
  cambia nada).
- El orden se aplica después de juntar todo (incluido lo de los motores que se
  consultan aparte) y antes de recortar. La memoria (Postgres) guarda el puesto de
  SearXNG, como hoy: no cambia.

### Reordenamiento con el modelo

- Un solo pedido al modelo con la búsqueda y los primeros 20 resultados numerados
  (título, dominio y resumen recortado). Se le pide la lista de números en orden, del
  más útil al menos útil para la búsqueda.
- Se toma lo que sirva de la respuesta: números válidos, sin repetir. Los que falten
  quedan después, en el orden por familia. Si no hay ningún número válido, es
  "respuesta ilegible".
- Tiempo máximo: `SEARCHGIRL_ORDEN_TIMEOUT` (por defecto 30 s). El reordenamiento no
  consume turno del ritmo de SearXNG.
- Usa el mismo cliente de modelo que la Respuesta IA (`internal/llm`).

### Banco

- `searchgirl eval -orden searxng|familias|modelo`: el banco pide ese orden y el
  reporte lo anota. Sin `-orden`, no manda el parámetro (rige el de fábrica). Para `modelo`, el reporte suma el tiempo de cada búsqueda y el
  resumen muestra el promedio y el máximo.
- Unos 15 casos nuevos de tipo `enterrado`: búsquedas donde hoy la respuesta aparece
  entre el puesto 4 y el 20. Se eligen probándolos contra producción: se escriben
  más de 15 candidatos y se quedan los que cumplen. Los aceptables salen de
  conocimiento general, como en los demás casos.
- Ojo con el sesgo: elegir casos porque hoy salen mal favorece a cualquier cambio.
  Por eso la decisión mira también el banco de siempre (los 56), que no puede
  empeorar.

### Cómo se decide

- `familias` queda de fábrica si en los 56 de siempre no empeora (top 3 y MRR) y en
  los `enterrado` mejora el MRR.
- `modelo` queda disponible si en el banco completo mejora el MRR respecto de
  `familias`. Si no mejora, el parámetro se deja pero el README dice que no ayuda con
  el modelo actual.
- El tiempo del modelo se informa, no decide: el cliente que lo pide ya aceptó
  esperar.

## Cómo se prueba (lo hace Claude entero)

1. Tests de Go primero, en rojo y después en verde: familias (formato, variantes,
   motores sin familia), el cálculo del puntaje, `orden` en la API y en el MCP (400
   con valor desconocido, clave de caché), el reordenamiento (respuesta buena,
   parcial, ilegible, lenta, sin modelo), y el banco con `-orden`.
2. Suite completa verde.
3. Publicar la versión y deployar searchgirl en producción.
4. Elegir los casos `enterrado` contra producción.
5. Correr el banco tres veces (`searxng`, `familias`, `modelo`), comparar y decidir
   según "Cómo se decide". Si `familias` gana, cambiar el de fábrica, publicar y
   deployar.
6. Probar la página a mano: que busque igual de rápido y no cambie.

## Lo que queda a criterio de quien lo construye

- El texto exacto del pedido al modelo y cuánto se recorta cada resumen.
- Nombres internos de funciones y archivos.
- Cómo se redondea el puntaje (se guarda como número con decimales, como hoy).
