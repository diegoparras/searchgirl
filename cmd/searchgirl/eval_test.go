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
)

func TestRunEvalEscribeReporte(t *testing.T) {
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
