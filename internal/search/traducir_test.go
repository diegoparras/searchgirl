package search

import (
	"reflect"
	"strings"
	"testing"

	"github.com/diegoparras/searchgirl/internal/searx"
)

func codigos(is []Idioma) []string {
	var out []string
	for _, i := range is {
		out = append(out, i.Codigo)
	}
	return out
}

func TestParseMundo(t *testing.T) {
	if got, err := ParseMundo("", []string{"en"}); err != nil || got != nil {
		t.Fatalf(`"" = %v, %v; quiero nil`, got, err)
	}
	got, err := ParseMundo("1", []string{"en", "zh"})
	if err != nil || !reflect.DeepEqual(codigos(got), []string{"en", "zh"}) {
		t.Fatalf(`"1" = %v, %v`, codigos(got), err)
	}
	got, err = ParseMundo(" ZH, en ,zh", nil)
	if err != nil || !reflect.DeepEqual(codigos(got), []string{"zh", "en"}) {
		t.Fatalf("lista = %v, %v", codigos(got), err)
	}
	if got[0].SearX != "zh-CN" || got[0].Nombre != "chino" {
		t.Fatalf("zh = %+v", got[0])
	}
	if _, err := ParseMundo("xx", nil); err == nil || !strings.Contains(err.Error(), `unknown mundo language "xx"`) {
		t.Fatalf("xx: err = %v", err)
	}
}

func TestProtegidas(t *testing.T) {
	for _, c := range []struct {
		consulta string
		want     []string
	}{
		{"cartera Jazmín Chebar negra", []string{"Jazmín Chebar"}},
		{"Jazmín Chebar camperas", []string{"Jazmín Chebar"}},
		{"Cartera de cuero", nil},
		{`zapatillas "topper" blancas`, []string{"topper"}},
		{"botas de Prüne", []string{"Prüne"}},
	} {
		if got := protegidas(c.consulta); !reflect.DeepEqual(got, c.want) {
			t.Errorf("protegidas(%q) = %q, quiero %q", c.consulta, got, c.want)
		}
	}
}

func TestReponer(t *testing.T) {
	if got := reponer("铆钉包", []string{"Jazmín Chebar"}); got != "铆钉包 Jazmín Chebar" {
		t.Errorf("falta la marca: %q", got)
	}
	if got := reponer("jazmín chebar 包", []string{"Jazmín Chebar"}); got != "jazmín chebar 包" {
		t.Errorf("ya estaba: %q", got)
	}
}

func TestLeerTraducciones(t *testing.T) {
	idiomas, _ := ParseMundo("zh,ru,ko", nil)
	resp := "Aquí van:\n- **zh**: \"铆钉真皮包\"\nru: кожаная сумка\nxx: nada\nko:\n"
	want := map[string]string{"zh": "铆钉真皮包", "ru": "кожаная сумка"}
	if got := leerTraducciones(resp, idiomas); !reflect.DeepEqual(got, want) {
		t.Fatalf("leerTraducciones = %q, quiero %q", got, want)
	}
}

func TestPromptTraducirBusquedaNombraIdiomas(t *testing.T) {
	idiomas, _ := ParseMundo("zh", nil)
	p := promptTraducirBusqueda("cartera Jazmín Chebar", idiomas)
	for _, s := range []string{"cartera Jazmín Chebar", "zh", "chino", "marcas ni nombres propios"} {
		if !strings.Contains(p, s) {
			t.Errorf("el pedido no dice %q:\n%s", s, p)
		}
	}
}

func TestLeerResultadosTraducidos(t *testing.T) {
	resp := "Listo:\n1. Bolso de cuero ||| Hecho a mano\n2) Cartera con tachas\n7. fuera ||| x"
	want := map[int][2]string{1: {"Bolso de cuero", "Hecho a mano"}, 2: {"Cartera con tachas", ""}}
	if got := leerResultadosTraducidos(resp, 2); !reflect.DeepEqual(got, want) {
		t.Fatalf("leerResultadosTraducidos = %v, quiero %v", got, want)
	}
}

func TestPromptTraducirResultadosRecorta(t *testing.T) {
	zh, _ := idiomaDe("zh")
	largo := strings.Repeat("长", 300)
	p := promptTraducirResultados([]searx.Result{{Title: "铆钉包", Snippet: largo}}, zh)
	if strings.Contains(p, largo) || !strings.Contains(p, strings.Repeat("长", 200)) {
		t.Fatalf("el resumen no quedó recortado a 200:\n%s", p)
	}
	if !strings.Contains(p, "chino") || !strings.Contains(p, "1. 铆钉包 ||| ") {
		t.Fatalf("pedido:\n%s", p)
	}
}

// Un modelo chico repite la forma de la lista del pedido: "zh (chino): ...".
func TestLeerTraduccionesConNombreDelIdioma(t *testing.T) {
	idiomas, _ := ParseMundo("zh,ru", nil)
	resp := "zh (chino): 铆钉包\nru (ruso) : сумка"
	want := map[string]string{"zh": "铆钉包", "ru": "сумка"}
	if got := leerTraducciones(resp, idiomas); !reflect.DeepEqual(got, want) {
		t.Fatalf("leerTraducciones = %q, quiero %q", got, want)
	}
}
