package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// sinPausa reemplaza la espera entre búsquedas por una que sólo anota.
func sinPausa(t *testing.T) *[]time.Duration {
	t.Helper()
	var esperas []time.Duration
	antes := dormir
	dormir = func(d time.Duration) { esperas = append(esperas, d) }
	t.Cleanup(func() { dormir = antes })
	return &esperas
}

// servidorBanco responde cualquier búsqueda con un resultado y cuenta cuántas
// llegaron.
func servidorBanco(t *testing.T, n *int) (url, banco, tok string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*n++
		_, _ = w.Write([]byte(`{"results":[{"url":"https://x.com"}]}`))
	}))
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	banco = filepath.Join(dir, "banco.json")
	_ = os.WriteFile(banco, []byte(`{"casos":[
		{"id":"a","tipo":"dato","consulta":"a","aceptables":["x.com"]},
		{"id":"b","tipo":"dato","consulta":"b","aceptables":["x.com"]},
		{"id":"c","tipo":"dato","consulta":"c","aceptables":["x.com"]}]}`), 0o600)
	tok = filepath.Join(dir, "token")
	_ = os.WriteFile(tok, []byte("t"), 0o600)
	return srv.URL, banco, tok
}

// Una ráfaga de búsquedas seguidas hace que Google y Bing bloqueen la salida:
// el banco espera entre una búsqueda y la siguiente (por defecto 20 s), y no
// después de la última. La pausa queda en el reporte.
func TestRunEvalPausaEntreBusquedas(t *testing.T) {
	esperas := sinPausa(t)
	var n int
	base, banco, tok := servidorBanco(t, &n)
	salida := t.TempDir()
	var out, errb bytes.Buffer
	if code := runEval([]string{"-base", base, "-token-file", tok, "-banco", banco, "-salida", salida}, &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if n != 3 || len(*esperas) != 2 || (*esperas)[0] != 20*time.Second {
		t.Fatalf("búsquedas=%d esperas=%v, quiero 3 y [20s 20s]", n, *esperas)
	}
	files, _ := filepath.Glob(filepath.Join(salida, "*.json"))
	raw, _ := os.ReadFile(files[0])
	if !strings.Contains(string(raw), `"pausa": "20s"`) {
		t.Fatalf("el reporte no dice la pausa:\n%s", raw)
	}
	*esperas = nil
	if code := runEval([]string{"-base", base, "-token-file", tok, "-banco", banco, "-salida", salida, "-pausa", "0"}, &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if len(*esperas) != 0 {
		t.Fatalf("con -pausa 0 esperó %v", *esperas)
	}
}

func TestRunEvalEscribeReporte(t *testing.T) {
	sinPausa(t)
	const token = "token-super-secreto"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Query().Get("q") {
		case "afip":
			_, _ = w.Write([]byte(`{"results":[{"url":"https://x.com"},{"url":"https://www.afip.gob.ar/"}]}`))
		default:
			_, _ = w.Write([]byte(`{"results":[{"url":"https://x.com"}]}`))
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	banco := filepath.Join(dir, "banco.json")
	_ = os.WriteFile(banco, []byte(`{"casos":[
		{"id":"afip","tipo":"sitio","consulta":"afip","aceptables":["afip.gob.ar"]},
		{"id":"nada","tipo":"dato","consulta":"otra","aceptables":["nada.com"]}]}`), 0o600)
	tokFile := filepath.Join(dir, "token")
	_ = os.WriteFile(tokFile, []byte(token+"\n"), 0o600)
	salida := filepath.Join(dir, "resultados")

	var out, errb bytes.Buffer
	code := runEval([]string{"-base", srv.URL, "-token-file", tokFile, "-banco", banco, "-salida", salida, "-etiqueta", "prueba"}, &out, &errb)
	if code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, errb.String())
	}
	files, _ := filepath.Glob(filepath.Join(salida, "*-prueba.json"))
	if len(files) != 1 {
		t.Fatalf("reportes = %v", files)
	}
	raw, _ := os.ReadFile(files[0])
	var rep struct {
		Etiqueta string `json:"etiqueta"`
		BaseHost string `json:"base_host"`
		Resumen  struct {
			Casos int `json:"casos"`
			Top3  int `json:"top3"`
		} `json:"resumen"`
	}
	if err := json.Unmarshal(raw, &rep); err != nil {
		t.Fatalf("reporte: %v", err)
	}
	if rep.Resumen.Casos != 2 || rep.Resumen.Top3 != 1 || rep.Etiqueta != "prueba" || strings.Contains(rep.BaseHost, "http") {
		t.Fatalf("reporte = %+v", rep)
	}
	for _, s := range []string{"top 3", "top 10", "MRR"} {
		if !strings.Contains(out.String(), s) {
			t.Errorf("la salida no dice %q:\n%s", s, out.String())
		}
	}
	if strings.Contains(string(raw), token) || strings.Contains(out.String(), token) || strings.Contains(errb.String(), token) {
		t.Fatal("el token aparece en el reporte o en la salida")
	}
}

func TestRunEvalSinBase(t *testing.T) {
	var out, errb bytes.Buffer
	if code := runEval([]string{"-token-file", "x"}, &out, &errb); code != 2 {
		t.Fatalf("exit %d, quiero 2", code)
	}
	if !strings.Contains(errb.String(), "-base") {
		t.Fatalf("stderr no explica el uso: %s", errb.String())
	}
}

// -tipos corre sólo los casos de esos tipos.
func TestRunEvalFiltraTipos(t *testing.T) {
	sinPausa(t)
	var n int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		_, _ = w.Write([]byte(`{"results":[{"url":"https://x.com"}]}`))
	}))
	defer srv.Close()
	dir := t.TempDir()
	banco := filepath.Join(dir, "banco.json")
	_ = os.WriteFile(banco, []byte(`{"casos":[
		{"id":"s","tipo":"sitio","consulta":"s","aceptables":["x.com"]},
		{"id":"d","tipo":"dato","consulta":"d","aceptables":["x.com"]},
		{"id":"c","tipo":"chino","consulta":"c","idioma":"zh","aceptables":["x.com"]}]}`), 0o600)
	tok := filepath.Join(dir, "token")
	_ = os.WriteFile(tok, []byte("t"), 0o600)
	var out, errb bytes.Buffer
	code := runEval([]string{"-base", srv.URL, "-token-file", tok, "-banco", banco, "-salida", dir, "-tipos", "chino,dato"}, &out, &errb)
	if code != 0 || n != 2 || !strings.Contains(out.String(), "2 casos") {
		t.Fatalf("exit %d, pedidos %d, salida:\n%s%s", code, n, out.String(), errb.String())
	}
	errb.Reset()
	if code := runEval([]string{"-base", srv.URL, "-token-file", tok, "-banco", banco, "-salida", dir, "-tipos", "marciano"}, &out, &errb); code != 2 || !strings.Contains(errb.String(), "chino") {
		t.Fatalf("tipo desconocido: exit %d, stderr %q", code, errb.String())
	}
}

// -solo sin -motores no tiene qué probar.
func TestRunEvalSoloSinMotores(t *testing.T) {
	var out, errb bytes.Buffer
	if code := runEval([]string{"-base", "https://x", "-token-file", "x", "-solo"}, &out, &errb); code != 2 || !strings.Contains(errb.String(), "uso:") {
		t.Fatalf("exit %d, stderr %q", code, errb.String())
	}
}

func TestRunEvalOrdenInvalido(t *testing.T) {
	var n int
	url, banco, tok := servidorBanco(t, &n)
	var out, errb bytes.Buffer
	code := runEval([]string{"-base", url, "-token-file", tok, "-banco", banco, "-orden", "azar"}, &out, &errb)
	if code != 2 || !strings.Contains(errb.String(), "uso:") || n != 0 {
		t.Fatalf("exit %d, búsquedas %d, stderr: %s", code, n, errb.String())
	}
}

func TestRunEvalReporteAnotaOrden(t *testing.T) {
	sinPausa(t)
	var n int
	url, banco, tok := servidorBanco(t, &n)
	salida := t.TempDir()
	var out, errb bytes.Buffer
	code := runEval([]string{"-base", url, "-token-file", tok, "-banco", banco, "-salida", salida, "-etiqueta", "o", "-orden", "familias"}, &out, &errb)
	if code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, errb.String())
	}
	files, _ := filepath.Glob(filepath.Join(salida, "*-o.json"))
	if len(files) != 1 {
		t.Fatalf("reportes = %v", files)
	}
	raw, _ := os.ReadFile(files[0])
	if !strings.Contains(string(raw), `"orden": "familias"`) {
		t.Fatalf("reporte sin orden:\n%s", raw)
	}
	if !strings.Contains(out.String(), "tiempo promedio") {
		t.Fatalf("la salida no dice el tiempo:\n%s", out.String())
	}
}

func TestRunEvalMundoInvalido(t *testing.T) {
	var n int
	url, banco, tok := servidorBanco(t, &n)
	var out, errb bytes.Buffer
	code := runEval([]string{"-base", url, "-token-file", tok, "-banco", banco, "-mundo", "chino"}, &out, &errb)
	if code != 2 || !strings.Contains(errb.String(), "uso:") || n != 0 {
		t.Fatalf("exit %d, búsquedas %d, stderr: %s", code, n, errb.String())
	}
}

func TestRunEvalReporteAnotaMundo(t *testing.T) {
	sinPausa(t)
	var n int
	url, banco, tok := servidorBanco(t, &n)
	salida := t.TempDir()
	var out, errb bytes.Buffer
	code := runEval([]string{"-base", url, "-token-file", tok, "-banco", banco, "-salida", salida, "-etiqueta", "m", "-mundo", "1"}, &out, &errb)
	if code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, errb.String())
	}
	files, _ := filepath.Glob(filepath.Join(salida, "*-m.json"))
	if len(files) != 1 {
		t.Fatalf("reportes = %v", files)
	}
	raw, _ := os.ReadFile(files[0])
	if !strings.Contains(string(raw), `"mundo": "1"`) {
		t.Fatalf("reporte sin mundo:\n%s", raw)
	}
}

func TestRunEvalSoloMundoSinMundo(t *testing.T) {
	var n int
	url, banco, tok := servidorBanco(t, &n)
	var out, errb bytes.Buffer
	code := runEval([]string{"-base", url, "-token-file", tok, "-banco", banco, "-solo-mundo"}, &out, &errb)
	if code != 2 || !strings.Contains(errb.String(), "uso:") || !strings.Contains(errb.String(), "-solo-mundo") || n != 0 {
		t.Fatalf("exit %d, búsquedas %d, stderr: %s", code, n, errb.String())
	}
}

func TestRunEvalReporteAnotaSoloMundo(t *testing.T) {
	sinPausa(t)
	var n int
	url, banco, tok := servidorBanco(t, &n)
	salida := t.TempDir()
	var out, errb bytes.Buffer
	code := runEval([]string{"-base", url, "-token-file", tok, "-banco", banco, "-salida", salida, "-etiqueta", "sm", "-mundo", "1", "-solo-mundo"}, &out, &errb)
	files, _ := filepath.Glob(filepath.Join(salida, "*-sm.json"))
	if code != 0 || len(files) != 1 {
		t.Fatalf("exit %d, reportes %v, stderr: %s", code, files, errb.String())
	}
	raw, _ := os.ReadFile(files[0])
	if !strings.Contains(string(raw), `"solo_mundo": true`) {
		t.Fatalf("reporte sin solo_mundo:\n%s", raw)
	}
}
