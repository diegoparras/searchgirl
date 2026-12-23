package search

import (
	"fmt"
	"strings"
)

// Idioma es un idioma al que se puede salir a buscar con mundo.
type Idioma struct {
	Codigo string // el que se usa en el parámetro mundo
	Nombre string // en castellano, para el modelo y la página
	SearX  string // el que se le pasa a SearXNG como language
}

// IdiomasMundo son los idiomas que acepta el parámetro mundo.
var IdiomasMundo = []Idioma{
	{"en", "inglés", "en"},
	{"zh", "chino", "zh-CN"},
	{"ru", "ruso", "ru"},
	{"ko", "coreano", "ko"},
	{"ja", "japonés", "ja"},
	{"cs", "checo", "cs"},
	{"de", "alemán", "de"},
	{"fr", "francés", "fr"},
	{"pt", "portugués", "pt"},
	{"it", "italiano", "it"},
}

// DefaultMundoIdiomas es la lista de fábrica de mundo=1. Sólo inglés: en el
// banco acierta lo mismo que con zh, ru y ko sumados, en un tercio del tiempo.
const DefaultMundoIdiomas = "en"

func idiomaDe(codigo string) (Idioma, bool) {
	for _, i := range IdiomasMundo {
		if i.Codigo == codigo {
			return i, true
		}
	}
	return Idioma{}, false
}

// NombreIdioma da el nombre en castellano de un código ("" si no existe).
func NombreIdioma(codigo string) string {
	i, _ := idiomaDe(codigo)
	return i.Nombre
}

// ParseMundo lee el parámetro mundo: vacío = sin mundo; "1" = la lista de
// fábrica; si no, códigos separados por coma, en el orden pedido y sin
// repetir.
func ParseMundo(valor string, fabrica []string) ([]Idioma, error) {
	valor = strings.TrimSpace(valor)
	if valor == "" {
		return nil, nil
	}
	pedidos := strings.Split(valor, ",")
	if valor == "1" {
		pedidos = fabrica
	}
	var out []Idioma
	visto := map[string]bool{}
	for _, p := range pedidos {
		c := strings.ToLower(strings.TrimSpace(p))
		if c == "" || visto[c] {
			continue
		}
		i, ok := idiomaDe(c)
		if !ok {
			validos := make([]string, len(IdiomasMundo))
			for k, v := range IdiomasMundo {
				validos[k] = v.Codigo
			}
			return nil, fmt.Errorf("unknown mundo language %q (valid: %s, or 1)", c, strings.Join(validos, ", "))
		}
		visto[c] = true
		out = append(out, i)
	}
	return out, nil
}
