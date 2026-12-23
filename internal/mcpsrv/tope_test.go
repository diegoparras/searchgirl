package mcpsrv

import "testing"

// Con mundo, lo de afuera va después de los primeros 10: con el tope de
// siempre un agente no vería ninguno.
func TestTopeDeResultados(t *testing.T) {
	casos := []struct {
		nombre string
		in     searchIn
		want   int
	}{
		{"de fábrica", searchIn{}, 10},
		{"con mundo", searchIn{Mundo: "zh"}, 20},
		{"con mundo y tope pedido", searchIn{Mundo: "zh", MaxResults: 5}, 5},
		{"más del máximo", searchIn{MaxResults: 80}, 30},
	}
	for _, c := range casos {
		if got := topeResultados(c.in); got != c.want {
			t.Errorf("%s: tope %d, quiero %d", c.nombre, got, c.want)
		}
	}
}
