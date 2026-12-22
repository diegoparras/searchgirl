package eval

import (
	"os"
	"path/filepath"
	"testing"
)

func escribir(t *testing.T, contenido string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "banco.json")
	if err := os.WriteFile(p, []byte(contenido), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestBancoDelRepoEsValido(t *testing.T) {
	casos, err := CargarBanco("../../eval/banco.json")
	if err != nil {
		t.Fatalf("CargarBanco: %v", err)
	}
	if len(casos) < 40 {
		t.Fatalf("el banco tiene %d casos, quiero al menos 40", len(casos))
	}
	porTipo := map[string]int{}
	for _, c := range casos {
		porTipo[c.Tipo]++
	}
	for _, tipo := range []string{"sitio", "dato", "argentina", "producto", "tecnica", "noticias", "ingles", "mundo", "enterrado"} {
		if porTipo[tipo] < 3 {
			t.Errorf("tipo %q: %d casos, quiero al menos 3", tipo, porTipo[tipo])
		}
	}
	// Casos escritos en el idioma de los motores de ese idioma: el chino, el
	// ruso y el coreano no se escriben con letras latinas.
	idiomas := map[string]string{"chino": "zh", "ruso": "ru", "coreano": "ko", "checo": "cs"}
	for tipo := range idiomas {
		if porTipo[tipo] < 3 {
			t.Errorf("tipo %q: %d casos, quiero al menos 3", tipo, porTipo[tipo])
		}
	}
	for _, c := range casos {
		idioma, ok := idiomas[c.Tipo]
		if !ok {
			continue
		}
		if c.Idioma != idioma {
			t.Errorf("%s: idioma %q, quiero %q", c.ID, c.Idioma, idioma)
		}
		if c.Tipo != "checo" && !tieneNoASCII(c.Consulta) {
			t.Errorf("%s: la consulta %q no está escrita en %s", c.ID, c.Consulta, c.Tipo)
		}
	}
}

func tieneNoASCII(s string) bool {
	for _, r := range s {
		if r > 127 {
			return true
		}
	}
	return false
}

func TestCargarBancoValida(t *testing.T) {
	malos := map[string]string{
		"id repetido": `{"casos":[
			{"id":"a","tipo":"sitio","consulta":"x","aceptables":["x.com"]},
			{"id":"a","tipo":"sitio","consulta":"y","aceptables":["y.com"]}]}`,
		"consulta vacía": `{"casos":[{"id":"a","tipo":"sitio","consulta":"  ","aceptables":["x.com"]}]}`,
		"sin aceptables": `{"casos":[{"id":"a","tipo":"sitio","consulta":"x","aceptables":[]}]}`,
		"sin id":         `{"casos":[{"id":"","tipo":"sitio","consulta":"x","aceptables":["x.com"]}]}`,
	}
	for nombre, js := range malos {
		if _, err := CargarBanco(escribir(t, js)); err == nil {
			t.Errorf("%s: CargarBanco no devolvió error", nombre)
		}
	}

	bien := `{"casos":[
		{"id":"afip","tipo":"sitio","consulta":"AFIP constancia de inscripción","categoria":"general","idioma":"es","aceptables":["afip.gob.ar"]},
		{"id":"go","tipo":"tecnica","consulta":"go context withtimeout","aceptables":["pkg.go.dev/context"]}]}`
	casos, err := CargarBanco(escribir(t, bien))
	if err != nil {
		t.Fatalf("CargarBanco: %v", err)
	}
	if len(casos) != 2 || casos[0].ID != "afip" || casos[1].Aceptables[0] != "pkg.go.dev/context" {
		t.Fatalf("casos = %+v", casos)
	}
}
