package search

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/diegoparras/searchgirl/internal/searx"
)

var entreComillas = regexp.MustCompile(`"([^"]+)"`)

// protegidas son las partes de la búsqueda que no se traducen: lo que va
// entre comillas, las secuencias de dos o más palabras con mayúscula
// ("Jazmín Chebar") y las palabras sueltas con mayúscula que no son la
// primera (la primera suele ir con mayúscula por costumbre).
func protegidas(consulta string) []string {
	var out []string
	for _, m := range entreComillas.FindAllStringSubmatch(consulta, -1) {
		if s := strings.TrimSpace(m[1]); s != "" {
			out = append(out, s)
		}
	}
	resto := entreComillas.ReplaceAllString(consulta, " | ")
	var racha []string
	inicio := -1
	cerrar := func() {
		if len(racha) >= 2 || (len(racha) == 1 && inicio > 0) {
			out = append(out, strings.Join(racha, " "))
		}
		racha, inicio = nil, -1
	}
	for i, w := range strings.Fields(resto) {
		w = strings.Trim(w, ",.;:!?()¿¡")
		r, _ := utf8.DecodeRuneInString(w)
		if w != "" && unicode.IsUpper(r) {
			if racha == nil {
				inicio = i
			}
			racha = append(racha, w)
			continue
		}
		cerrar()
	}
	cerrar()
	return out
}

// reponer agrega al final de la traducción cada parte protegida que el
// modelo haya perdido o traducido.
func reponer(traduccion string, prot []string) string {
	traduccion = strings.TrimSpace(traduccion)
	for _, p := range prot {
		if !strings.Contains(strings.ToLower(traduccion), strings.ToLower(p)) {
			traduccion += " " + p
		}
	}
	return traduccion
}

// promptTraducirBusqueda pide en un solo pedido la búsqueda en todos los
// idiomas, una línea por idioma.
func promptTraducirBusqueda(consulta string, idiomas []Idioma) string {
	var b strings.Builder
	b.WriteString("Traducí esta búsqueda web a cada idioma de la lista, como la escribiría alguien que busca en ese idioma.\n")
	b.WriteString("No traduzcas marcas ni nombres propios: dejalos igual.\n")
	b.WriteString("Respondé sólo una línea por idioma, con el código, dos puntos y la traducción. Sin otro texto.\n\n")
	fmt.Fprintf(&b, "Búsqueda: %s\n\nIdiomas:\n", consulta)
	for _, i := range idiomas {
		fmt.Fprintf(&b, "%s (%s)\n", i.Codigo, i.Nombre)
	}
	return b.String()
}

// limpiarLinea saca viñetas, negritas y espacios del principio de una línea
// de respuesta del modelo.
func limpiarLinea(l string) string {
	l = strings.ReplaceAll(l, "**", "")
	return strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "-*•·"))
}

// sinComillas saca las comillas que el modelo pone alrededor de un texto.
func sinComillas(s string) string {
	return strings.TrimSpace(strings.Trim(strings.TrimSpace(s), "\"'«»“”「」`"))
}

// leerTraducciones saca de la respuesta las líneas "código: traducción" de
// los idiomas pedidos; ignora el resto.
func leerTraducciones(respuesta string, idiomas []Idioma) map[string]string {
	pedido := map[string]bool{}
	for _, i := range idiomas {
		pedido[i.Codigo] = true
	}
	out := map[string]string{}
	for _, l := range strings.Split(respuesta, "\n") {
		l = strings.Replace(limpiarLinea(l), "：", ":", 1)
		cod, txt, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		// "zh (chino)": el modelo puede repetir la forma de la lista.
		cod, _, _ = strings.Cut(strings.TrimSpace(cod), " ")
		cod = strings.ToLower(sinComillas(strings.TrimSuffix(cod, "(")))
		txt = sinComillas(txt)
		if !pedido[cod] || txt == "" {
			continue
		}
		if _, ya := out[cod]; !ya {
			out[cod] = txt
		}
	}
	return out
}

// promptTraducirResultados pide los títulos y resúmenes de un idioma en
// castellano, una línea por resultado: "N. título ||| resumen".
func promptTraducirResultados(rs []searx.Result, idioma Idioma) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Traducí al castellano estos resultados de búsqueda, que están en %s.\n", idioma.Nombre)
	b.WriteString("No traduzcas marcas ni nombres propios.\n")
	b.WriteString("Respondé sólo una línea por resultado, con el mismo número y la misma forma: número, punto, título, ||| y resumen. Sin otro texto.\n\n")
	for i, r := range rs {
		fmt.Fprintf(&b, "%d. %s ||| %s\n", i+1, unaLinea(r.Title), unaLinea(recortar(r.Snippet, 200)))
	}
	return b.String()
}

// unaLinea junta en una línea un texto que trae saltos.
func unaLinea(s string) string { return strings.Join(strings.Fields(s), " ") }

var numeroDeLinea = regexp.MustCompile(`^(\d+)\s*[.)]\s*(.*)$`)

// leerResultadosTraducidos saca de la respuesta, por número de resultado
// (1..n), el título y el resumen traducidos.
func leerResultadosTraducidos(respuesta string, n int) map[int][2]string {
	out := map[int][2]string{}
	for _, l := range strings.Split(respuesta, "\n") {
		m := numeroDeLinea.FindStringSubmatch(limpiarLinea(l))
		if m == nil {
			continue
		}
		i, err := strconv.Atoi(m[1])
		if err != nil || i < 1 || i > n {
			continue
		}
		tit, res, _ := strings.Cut(m[2], "|||")
		tit, res = sinComillas(tit), sinComillas(res)
		if tit == "" {
			continue
		}
		if _, ya := out[i]; !ya {
			out[i] = [2]string{tit, res}
		}
	}
	return out
}
