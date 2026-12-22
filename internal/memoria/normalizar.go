package memoria

import (
	"net/url"
	"strings"
)

// NormalizarConsulta deja la búsqueda en minúsculas y con un solo espacio
// entre palabras: "Jazmín  CHEBAR" y "jazmín chebar" son la misma.
func NormalizarConsulta(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(s)), " ")
}

// NormalizarURL hace que la misma página cuente una sola vez: dominio en
// minúsculas, sin "www." y sin fragmento. El resto queda igual. Lo que no es
// una URL con dominio vuelve sin cambios (sólo sin espacios en los bordes).
func NormalizarURL(s string) string {
	s = strings.TrimSpace(s)
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return s
	}
	u.Host = strings.TrimPrefix(strings.ToLower(u.Host), "www.")
	u.Fragment = ""
	u.RawFragment = ""
	return u.String()
}

// dominio es el host normalizado de una URL ya normalizada.
func dominio(s string) string {
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	return u.Hostname()
}
