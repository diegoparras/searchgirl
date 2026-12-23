# Banco de prueba

`banco.json` son 70 búsquedas fijas. Cada una dice qué sitios son una respuesta
aceptable (un dominio vale también para sus subdominios; con `/` es un prefijo
de dirección). La medida es **en qué puesto aparece el primer aceptable**: una
búsqueda es buena cuando lo que se busca está en los primeros resultados.

Se corre contra la API de una Searchgirl con un token de la API:

```
searchgirl eval -base https://tu-searchgirl -token-file ~/banco.token -etiqueta inicial
```

Escribe `resultados/AAAA-MM-DD-<etiqueta>.json` y muestra el resumen: cuántas
búsquedas tienen un aceptable en el top 3 y en el top 10, el MRR (promedio de
1/puesto) y, por motor, cuántos aciertos aportó, cuántos sólo él y cuántas
veces falló. El token nunca se imprime ni se guarda.

## Probar un motor

Para ver si un motor sirve, sin tocar las búsquedas de los demás clientes:

```
searchgirl eval -base https://tu-searchgirl -token-file ~/banco.token -motores baidu -solo -tipos chino -etiqueta prueba-baidu
```

- `-motores` elige los motores (van como `engines`); el motor puede estar
  apagado en SearXNG (`disabled: true`), pero tiene que estar cargado (no
  `inactive: true`).
- `-solo` consulta sólo esos motores, sin sumar los de la categoría.
- `-tipos` corre sólo los casos de esos tipos (`sitio`, `dato`, `chino`...).

Las búsquedas del banco nunca van a la memoria: van con `memoria=no`.

## Comparar órdenes

Los casos de tipo `enterrado` son los que más dicen del orden: cuando se eligieron (22/12/2026,
orden `searxng`), la respuesta estaba entre el puesto 4 y el 20. Ahí un mejor orden se nota;
en el resto, la respuesta ya suele estar primera.

```
searchgirl eval -base https://tu-searchgirl -token-file ~/banco.token -orden familias -etiqueta orden-familias
```

- `-orden` pide `searxng`, `familias` o `modelo` (ver el README principal). Sin `-orden` rige el
  de fábrica de esa Searchgirl. El reporte lo anota.
- El resumen dice cuánto tardó cada búsqueda en promedio y la más lenta (sin la pausa). Con
  `modelo`, dice también en cuántos casos el modelo no llegó a ordenar (`aviso_orden`).

## Dos tokens

- `banco`: sin motores privados. Es el de todos los días y no cuesta nada.
- `banco-brave`: con Brave (figura en `SEARCHGIRL_SEARXNG_TOKENS`). Cada corrida
  gasta unas 70 consultas de Brave (unos 35 centavos de dólar): se usa sólo en
  las mediciones que cierran una etapa.

## Cuidados

- Entre una búsqueda y la siguiente el banco espera 20 segundos (`-pausa`), y
  una corrida completa tarda unos 20 minutos. Sin pausa, 44 búsquedas seguidas desde la
  misma salida hacen que Google y Bing la bloqueen: pasó en la primera medición
  (2026-12-22), y el bloqueo afecta también a los demás clientes. No bajarla.

- La caché de Searchgirl vive en memoria y se borra en cada deploy. Dos
  corridas seguidas sin deploy en el medio miden la caché, no los motores.
- Los casos `chino`, `ruso`, `coreano` y `checo` están escritos en ese idioma:
  miden a los motores de cada idioma (Baidu, Yandex, Naver, Seznam...), que
  sólo entran en búsquedas en su idioma. Los casos `mundo`, en castellano, los
  mide la búsqueda en el mundo (etapa 4).
- Los casos `mundo` tienen la respuesta en sitios chinos, rusos o coreanos:
  suelen quedar lejos o sin acierto hasta que exista la búsqueda en otros
  idiomas. Son la línea de base de esa etapa.
- Si un aceptable deja de existir (un sitio cambia de dominio), se corrige el
  banco en un commit propio, nunca junto con un cambio de motores.

## Medir el mundo

Los casos de tipo `mundo` buscan en castellano algo que está en un sitio de otro idioma (Baidu
Baike, Zhihu, Taobao, Habr, Yandex Market, Naver). Son los que más dicen de buscar en el mundo.

```
searchgirl eval -base https://tu-searchgirl -token-file ~/banco.token -etiqueta mundo-no
searchgirl eval -base https://tu-searchgirl -token-file ~/banco.token -mundo 1 -etiqueta mundo-si
searchgirl eval -base https://tu-searchgirl -token-file ~/banco.token -mundo 1 -solo-mundo -tipos mundo -pausa 60s -etiqueta mundo-solo
```

- `-mundo` manda `mundo` en cada búsqueda: códigos de idioma separados por coma (`zh,en`) o `1`
  para la lista de fábrica de esa Searchgirl. El reporte lo anota.
- Con mundo cada búsqueda suma una por idioma (pasan por el ritmo) y dos pedidos al modelo; el
  cliente del banco espera hasta 150 s por búsqueda.
- `-solo-mundo` mide sólo lo de afuera. Hace falta para los casos `mundo`: en la lista completa lo
  de afuera va después de los primeros 10, así que el top 10 no lo ve nunca.
- Con pausa larga: los 70 casos con `-mundo 1` y 20 s de pausa voltearon a SearXNG.
- Para comparar: los de tipo `mundo` con `-solo-mundo` tienen que acertar más que sin mundo, y los
  de siempre no tienen que empeorar en top 3 ni en MRR.

Medido el 2026-12-23 con la 0.10.2, los 6 casos `mundo`:

| | top 3 | top 10 | tiempo promedio |
|---|---|---|---|
| sin mundo | 2 | 3 | 1,4 s |
| sólo lo de afuera, `en` | 6 | 6 | 26,7 s |
| sólo lo de afuera, `en,zh,ru,ko` | 5 | 6 | 88,4 s |

Por eso desde la 0.10.3 `mundo=1` es sólo inglés. Son pocos casos, y todos nombran el sitio que buscan. El acierto mira sólo el dominio.
