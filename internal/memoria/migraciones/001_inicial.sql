-- Memoria de Searchgirl: lo que traen los buscadores, sin quién buscó.
-- Nunca se guarda cliente, token, usuario, IP, hora ni cuántas veces se
-- buscó algo: sólo el día (date, sin hora).

CREATE TABLE busquedas (
    id        bigserial PRIMARY KEY,
    consulta  text NOT NULL,
    categoria text NOT NULL,
    idioma    text NOT NULL,
    pagina    int  NOT NULL,
    UNIQUE (consulta, categoria, idioma, pagina)
);

CREATE TABLE resultados (
    url        text PRIMARY KEY,
    dominio    text NOT NULL,
    titulo     text NOT NULL,
    resumen    text NOT NULL,
    primer_dia date NOT NULL,
    ultimo_dia date NOT NULL
);

-- Una fila por búsqueda + resultado + día: repetir la misma búsqueda el mismo
-- día no suma filas.
CREATE TABLE apariciones (
    busqueda_id bigint NOT NULL REFERENCES busquedas ON DELETE CASCADE,
    url         text   NOT NULL REFERENCES resultados ON DELETE CASCADE,
    dia         date   NOT NULL,
    puesto      int    NOT NULL,
    motores     text[] NOT NULL,
    PRIMARY KEY (busqueda_id, url, dia)
);

CREATE INDEX apariciones_dia ON apariciones (dia);
CREATE INDEX apariciones_url ON apariciones (url);
