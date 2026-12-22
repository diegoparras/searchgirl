// Package eval mide la calidad de Searchgirl con un banco fijo de búsquedas:
// para cada una sabe qué sitios son una respuesta aceptable y mira en qué
// puesto aparece el primero. Sin modelo que juzgue: el juicio es fijo y
// repetible, así dos corridas se pueden comparar.
package eval

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// Caso es una búsqueda del banco. Aceptables son dominios ("afip.gob.ar",
// también vale cualquier subdominio) o prefijos de host+ruta
// ("mercadolibre.com.ar/jazmin"), siempre sin "www." ni esquema.
type Caso struct {
	ID         string   `json:"id"`
	Tipo       string   `json:"tipo"`
	Consulta   string   `json:"consulta"`
	Categoria  string   `json:"categoria,omitempty"`
	Idioma     string   `json:"idioma,omitempty"`
	Aceptables []string `json:"aceptables"`
}

// CargarBanco lee un banco {"casos": [...]} y lo valida: cada caso necesita
// id único, consulta y al menos un aceptable.
func CargarBanco(path string) ([]Caso, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var banco struct {
		Casos []Caso `json:"casos"`
	}
	if err := json.Unmarshal(b, &banco); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	vistos := map[string]bool{}
	for i, c := range banco.Casos {
		switch {
		case strings.TrimSpace(c.ID) == "":
			return nil, fmt.Errorf("caso %d: falta id", i+1)
		case vistos[c.ID]:
			return nil, fmt.Errorf("caso %q: id repetido", c.ID)
		case strings.TrimSpace(c.Consulta) == "":
			return nil, fmt.Errorf("caso %q: consulta vacía", c.ID)
		case len(c.Aceptables) == 0:
			return nil, fmt.Errorf("caso %q: sin aceptables", c.ID)
		}
		vistos[c.ID] = true
	}
	return banco.Casos, nil
}
