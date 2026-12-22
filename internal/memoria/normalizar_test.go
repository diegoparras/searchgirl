package memoria

import "testing"

func TestNormalizarURL(t *testing.T) {
	casos := map[string]string{
		"https://WWW.Ejemplo.COM/Ruta?a=1#arriba": "https://ejemplo.com/Ruta?a=1",
		"https://ejemplo.com/Ruta?a=1":            "https://ejemplo.com/Ruta?a=1",
		"http://sub.Ejemplo.com":                  "http://sub.ejemplo.com",
		"  https://www.ejemplo.com/x  ":           "https://ejemplo.com/x",
		"no es una url":                           "no es una url",
	}
	for in, want := range casos {
		if got := NormalizarURL(in); got != want {
			t.Errorf("NormalizarURL(%q) = %q, quiero %q", in, got, want)
		}
	}
}

func TestNormalizarConsulta(t *testing.T) {
	if got := NormalizarConsulta("  Jazmín   CHEBAR\tcartera "); got != "jazmín chebar cartera" {
		t.Fatalf("NormalizarConsulta = %q", got)
	}
}
