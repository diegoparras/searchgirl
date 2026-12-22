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
	for _, tipo := range []string{"sitio", "dato", "argentina", "producto", "tecnica", "noticias", "ingles", "mundo"} {
		if porTipo[tipo] < 3 {
			t.Errorf("tipo %q: %d casos, quiero al menos 3", tipo, porTipo[tipo])
		}
	}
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
