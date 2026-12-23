package search

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/diegoparras/searchgirl/internal/searx"
)

// tiempoMundo es el tope de fábrica para todo el mundo de una búsqueda.
// Queda por debajo del WriteTimeout del servidor (120 s).
const tiempoMundo = 90 * time.Second

// porIdiomaMundo es cuántos resultados de cada idioma se suman.
const porIdiomaMundo = 20

// buscarMundo traduce la búsqueda, la hace en cada idioma, traduce de
// vuelta lo que trae y lo mezcla con la base. Lo que no se pudo hacer va
// en Meta.AvisoMundo; la base vuelve siempre.
func (s *Service) buscarMundo(ctx context.Context, q Query, idiomas []Idioma, base *searx.Response) *searx.Response {
	resp := base
	var avisos []string
	defer func() { resp.Meta.AvisoMundo = strings.Join(avisos, "; ") }()

	propio := strings.ToLower(strings.SplitN(q.Language, "-", 2)[0])
	var pedir []Idioma
	for _, i := range idiomas {
		if i.Codigo != propio {
			pedir = append(pedir, i)
		}
	}
	if len(pedir) == 0 {
		return resp
	}
	if s.Modelo == nil || !s.Modelo.Available() {
		avisos = append(avisos, "sin modelo configurado")
		return resp
	}
	if s.MundoTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, s.MundoTimeout)
		defer cancel()
	}

	trad, err := s.traducirBusqueda(ctx, q.Query, pedir)
	if err != nil {
		avisos = append(avisos, "no se pudo traducir la búsqueda")
		return resp
	}
	prot := protegidas(q.Query)

	// Cada idioma se traduce mientras se busca el siguiente: buscar pasa
	// por el ritmo y traducir por el modelo, y no se esperan entre sí.
	tandas := make([][]searx.Result, len(pedir))
	fallidas := make([]int, len(pedir))
	totales := make([]int, len(pedir))
	var wg sync.WaitGroup
	var consultados []string
	for n, idioma := range pedir {
		t, ok := trad[idioma.Codigo]
		if !ok {
			avisos = append(avisos, idioma.Nombre+": no se pudo traducir la búsqueda")
			continue
		}
		r, err := s.buscarBase(ctx, Query{
			Query: reponer(t, prot), Category: q.Category, Language: idioma.SearX,
			TimeRange: q.TimeRange, SafeSearch: q.SafeSearch, Page: 1,
			NoGuardar: q.NoGuardar, sinPrivados: true,
		}, "searxng")
		if err != nil {
			if ctx.Err() != nil {
				avisos = append(avisos, fmt.Sprintf("el mundo tardó más de %s", s.MundoTimeout))
				break
			}
			if errors.Is(err, ErrOcupado) {
				avisos = append(avisos, idioma.Nombre+": el ritmo estaba ocupado")
			} else {
				avisos = append(avisos, idioma.Nombre+": falló la búsqueda")
			}
			continue
		}
		consultados = append(consultados, idioma.Codigo)
		rs := r.Results
		if len(rs) > porIdiomaMundo {
			rs = rs[:porIdiomaMundo]
		}
		rs = append([]searx.Result(nil), rs...)
		for k := range rs {
			rs[k].Idioma = idioma.Codigo
		}
		tandas[n] = rs
		if !q.MundoOriginal && len(rs) > 0 {
			wg.Add(1)
			go func(n int, idioma Idioma) {
				defer wg.Done()
				fallidas[n], totales[n] = s.traducirResultados(ctx, tandas[n], idioma)
			}(n, idioma)
		}
	}
	wg.Wait()
	var afuera []searx.Result
	for n, idioma := range pedir {
		switch {
		case fallidas[n] > 0 && fallidas[n] == totales[n]:
			avisos = append(avisos, idioma.Nombre+": no se pudieron traducir los resultados")
		case fallidas[n] > 0:
			avisos = append(avisos, idioma.Nombre+": algunos títulos quedaron sin traducir")
		}
		afuera = append(afuera, tandas[n]...)
	}

	antes := len(resp.Results)
	resp.Results = mezclar(resp.Results, afuera)
	resp.Meta.Total += len(resp.Results) - antes
	resp.Meta.Mundo = consultados
	return resp
}

// traducirBusqueda pide la búsqueda en todos los idiomas en un solo pedido.
// Lo que ya se tradujo sale de la caché de traducciones.
func (s *Service) traducirBusqueda(ctx context.Context, consulta string, idiomas []Idioma) (map[string]string, error) {
	cods := make([]string, len(idiomas))
	for k, i := range idiomas {
		cods[k] = i.Codigo
	}
	key := "q|" + strings.ToLower(strings.TrimSpace(consulta)) + "|" + strings.Join(cods, ",")
	v, _, err := s.Traducciones.DoUnless(key, func() (any, error) {
		r, err := s.Modelo.Complete(ctx, promptTraducirBusqueda(consulta, idiomas))
		if err != nil {
			return nil, err
		}
		return leerTraducciones(r, idiomas), nil
	}, func(v any) bool { return len(v.(map[string]string)) == 0 })
	if err != nil {
		return nil, err
	}
	return v.(map[string]string), nil
}

// tandaTitulos es cuántos títulos van en cada pedido al modelo: con más,
// un modelo local chico no contesta antes del tope del cliente (60 s).
const tandaTitulos = 10

// traducirResultados pasa al castellano los títulos de un idioma, de a
// tandaTitulos por pedido; guarda el título original y deja el resumen como
// está. Cada tanda va por su lado: si una falla, las otras siguen. Devuelve
// cuántas tandas fallaron y cuántas hubo.
func (s *Service) traducirResultados(ctx context.Context, rs []searx.Result, idioma Idioma) (fallidas, total int) {
	for ini := 0; ini < len(rs); ini += tandaTitulos {
		fin := min(ini+tandaTitulos, len(rs))
		total++
		if !s.traducirTanda(ctx, rs[ini:fin], idioma) {
			fallidas++
		}
	}
	return fallidas, total
}

// traducirTanda traduce los títulos de una tanda en un solo pedido. Un
// título que el modelo no devolvió queda en su idioma. Devuelve false si
// el pedido falló entero.
func (s *Service) traducirTanda(ctx context.Context, rs []searx.Result, idioma Idioma) bool {
	h := sha256.New()
	for _, r := range rs {
		fmt.Fprintf(h, "%s\x00%s\x00", r.URL, r.Title)
	}
	key := "t|" + idioma.Codigo + "|" + hex.EncodeToString(h.Sum(nil))
	v, _, err := s.Traducciones.DoUnless(key, func() (any, error) {
		r, err := s.Modelo.Complete(ctx, promptTraducirTitulos(rs, idioma))
		if err != nil {
			return nil, err
		}
		return leerTitulosTraducidos(r, len(rs)), nil
	}, func(v any) bool { return len(v.(map[int]string)) == 0 })
	if err != nil {
		return false
	}
	trad := v.(map[int]string)
	if len(trad) == 0 {
		return false
	}
	for k := range rs {
		if t, ok := trad[k+1]; ok {
			rs[k].TituloOriginal, rs[k].Title = rs[k].Title, t
		}
	}
	return true
}

// baseIntacta es cuántos resultados de la búsqueda de siempre quedan arriba
// antes de que entre el primero de afuera: el banco mostró que intercalados
// desde el puesto 1 empujan hacia abajo lo que se buscaba.
const baseIntacta = 10

// mezclar suma los de afuera a la base sin repetir dirección (gana la base;
// entre idiomas, el primero). Los primeros baseIntacta de la base no se
// mueven; desde ahí los de afuera entran según el puntaje de SearXNG, como
// en una mezcla de dos filas ordenadas. La base conserva su orden (puede
// venir de orden=familias o modelo). Renumera.
func mezclar(base, afuera []searx.Result) []searx.Result {
	visto := map[string]bool{}
	for _, r := range base {
		visto[r.URL] = true
	}
	var nuevos []searx.Result
	for _, r := range afuera {
		if visto[r.URL] {
			continue
		}
		visto[r.URL] = true
		nuevos = append(nuevos, r)
	}
	sort.SliceStable(nuevos, func(a, b int) bool { return nuevos[a].Score > nuevos[b].Score })
	out := make([]searx.Result, 0, len(base)+len(nuevos))
	i, j := 0, 0
	for i < len(base) || j < len(nuevos) {
		if j >= len(nuevos) || (i < len(base) && (i < baseIntacta || base[i].Score >= nuevos[j].Score)) {
			out = append(out, base[i])
			i++
		} else {
			out = append(out, nuevos[j])
			j++
		}
	}
	for k := range out {
		out[k].Rank = k + 1
	}
	return out
}
