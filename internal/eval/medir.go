package eval

import (
	"net/url"
	"strings"

	"github.com/diegoparras/searchgirl/internal/searx"
)

// topN es hasta dónde cuenta un acierto para el resumen: "lo que busco está
// en los primeros resultados".
const topN = 10

// hostRuta devuelve el host en minúsculas sin "www." y la ruta, sin esquema
// ni fragmento. ok=false si no es una URL con host.
func hostRuta(raw string) (host, ruta string, ok bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "", "", false
	}
	host = strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	return host, u.EscapedPath(), true
}

// EsAceptable dice si url corresponde a alguno de los aceptables: una entrada
// sin "/" es un dominio (igual o subdominio); con "/" es un prefijo de
// host+ruta.
func EsAceptable(raw string, aceptables []string) bool {
	host, ruta, ok := hostRuta(raw)
	if !ok {
		return false
	}
	for _, a := range aceptables {
		a = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(a)), "www.")
		if a == "" {
			continue
		}
		if strings.Contains(a, "/") {
			if strings.HasPrefix(host+ruta, a) {
				return true
			}
			continue
		}
		if host == a || strings.HasSuffix(host, "."+a) {
			return true
		}
	}
	return false
}

// ResultadoCaso es lo que salió en un caso. Puesto 0 = ningún aceptable
// entre lo devuelto; Error no vacío = la búsqueda falló.
type ResultadoCaso struct {
	ID             string   `json:"id"`
	Puesto         int      `json:"puesto"`
	MotoresAcierto []string `json:"motores_acierto,omitempty"`
	Error          string   `json:"error,omitempty"`
	// Ms es lo que tardó la búsqueda, medido en el banco (sin la pausa).
	Ms int64 `json:"ms,omitempty"`
	// Devueltos, Fallaron y AvisoMundo dicen si la medición vale: un caso sin
	// acierto con motores caídos no es una mala respuesta del buscador.
	Devueltos  int      `json:"devueltos"`
	Fallaron   []string `json:"fallaron,omitempty"`
	AvisoMundo string   `json:"aviso_mundo,omitempty"`
}

// Medir busca el primer aceptable en la respuesta.
func Medir(c Caso, resp *searx.Response) ResultadoCaso {
	out := ResultadoCaso{ID: c.ID}
	if resp == nil {
		return out
	}
	out.Devueltos = len(resp.Results)
	out.Fallaron = resp.Meta.EnginesFailed
	out.AvisoMundo = resp.Meta.AvisoMundo
	for i, r := range resp.Results {
		if EsAceptable(r.URL, c.Aceptables) {
			out.Puesto = i + 1
			out.MotoresAcierto = append([]string(nil), r.Engines...)
			return out
		}
	}
	return out
}

// Motor resume lo que aportó un motor en todo el banco: Aportes son los
// resultados aceptables del top 10 en los que figura; Unicos, los que trajo
// él solo; Fallas, los casos en que no respondió.
type Motor struct {
	// Respondio: casos en que el motor trajo al menos un resultado.
	Respondio int `json:"respondio"`
	Aportes   int `json:"aportes"`
	Unicos    int `json:"unicos"`
	Fallas    int `json:"fallas"`
}

// Resumen de una corrida. MRR es el promedio de 1/puesto del primer
// aceptable (0 si no hubo), sobre todos los casos.
type Resumen struct {
	Casos    int              `json:"casos"`
	Top3     int              `json:"top3"`
	Top10    int              `json:"top10"`
	Errores  int              `json:"errores"`
	MRR      float64          `json:"mrr"`
	PorMotor map[string]Motor `json:"por_motor"`
	// MsPromedio y MsMax son los tiempos de los casos sin error.
	MsPromedio int64 `json:"ms_promedio"`
	MsMax      int64 `json:"ms_max"`
	// ConAvisoOrden cuenta los casos en que no se pudo aplicar el orden
	// pedido (por ejemplo, el modelo no contestó a tiempo).
	ConAvisoOrden int `json:"con_aviso_orden,omitempty"`
}

// Resumir junta los resultados de una corrida. respuestas (por id de caso)
// alimenta la tabla por motor; un caso con Error no tiene respuesta.
func Resumir(rs []ResultadoCaso, respuestas map[string]*searx.Response, casos []Caso) Resumen {
	s := Resumen{Casos: len(rs), PorMotor: map[string]Motor{}}
	porID := map[string]Caso{}
	for _, c := range casos {
		porID[c.ID] = c
	}
	var suma float64
	var msSuma, msCasos int64
	for _, r := range rs {
		if r.Error != "" {
			s.Errores++
			continue
		}
		msSuma += r.Ms
		msCasos++
		s.MsMax = max(s.MsMax, r.Ms)
		if r.Puesto > 0 {
			suma += 1 / float64(r.Puesto)
			if r.Puesto <= 3 {
				s.Top3++
			}
			if r.Puesto <= topN {
				s.Top10++
			}
		}
		resp := respuestas[r.ID]
		if resp == nil {
			continue
		}
		if resp.Meta.AvisoOrden != "" {
			s.ConAvisoOrden++
		}
		trajeron := map[string]bool{}
		for _, res := range resp.Results {
			for _, e := range res.Engines {
				trajeron[e] = true
			}
		}
		for e := range trajeron {
			m := s.PorMotor[e]
			m.Respondio++
			s.PorMotor[e] = m
		}
		for _, e := range resp.Meta.EnginesFailed {
			m := s.PorMotor[e]
			m.Fallas++
			s.PorMotor[e] = m
		}
		for i, res := range resp.Results {
			if i >= topN {
				break
			}
			if !EsAceptable(res.URL, porID[r.ID].Aceptables) {
				continue
			}
			for _, e := range res.Engines {
				m := s.PorMotor[e]
				m.Aportes++
				if len(res.Engines) == 1 {
					m.Unicos++
				}
				s.PorMotor[e] = m
			}
		}
	}
	if s.Casos > 0 {
		s.MRR = suma / float64(s.Casos)
	}
	if msCasos > 0 {
		s.MsPromedio = msSuma / msCasos
	}
	return s
}
