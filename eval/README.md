# Banco de prueba

`banco.json` son 44 búsquedas fijas. Cada una dice qué sitios son una respuesta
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

## Dos tokens

- `banco`: sin motores privados. Es el de todos los días y no cuesta nada.
- `banco-brave`: con Brave (figura en `SEARCHGIRL_SEARXNG_TOKENS`). Cada corrida
  gasta unas 44 consultas de Brave (unos 20 centavos de dólar): se usa sólo en
  las mediciones que cierran una etapa.

## Cuidados

- Entre una búsqueda y la siguiente el banco espera 20 segundos (`-pausa`), y
  una corrida tarda unos 15 minutos. Sin pausa, 44 búsquedas seguidas desde la
  misma salida hacen que Google y Bing la bloqueen: pasó en la primera medición
  (2026-12-22), y el bloqueo afecta también a los demás clientes. No bajarla.

- La caché de Searchgirl vive en memoria y se borra en cada deploy. Dos
  corridas seguidas sin deploy en el medio miden la caché, no los motores.
- Los casos `mundo` tienen la respuesta en sitios chinos, rusos o coreanos:
  suelen quedar lejos o sin acierto hasta que exista la búsqueda en otros
  idiomas. Son la línea de base de esa etapa.
- Si un aceptable deja de existir (un sitio cambia de dominio), se corrige el
  banco en un commit propio, nunca junto con un cambio de motores.
