package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/VelosoSolutionP/esteira-qa/internal/config"
	"github.com/VelosoSolutionP/esteira-qa/internal/nucleo"
)

func TestCaminho(t *testing.T) {
	var d any
	json.Unmarshal([]byte(`{"a":{"b":[1,{"c":"x"}]},"k-1":2}`), &d)
	casos := map[string]any{"$.a.b[1].c": "x", "$.a.b.length": 2.0, `$["k-1"]`: 2.0, "$.a.b[-1].c": "x"}
	for e, esp := range casos {
		if v, ok := Caminho(d, e); !ok || v != esp {
			t.Errorf("%s = %v %v", e, v, ok)
		}
	}
	if _, ok := Caminho(d, "$.a.z"); ok {
		t.Error("caminho inexistente achado")
	}
}

func servidor() *httptest.Server {
	pedidos := 0
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/saude":
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"status":"ok"}`))
		case r.Method == "POST" && r.URL.Path == "/pedidos":
			pedidos++
			w.WriteHeader(201)
			w.Write([]byte(`{"id":"p-1","total":50,"token":"` + r.Header.Get("Authorization") + `"}`))
		case r.URL.Path == "/pedidos/p-1":
			w.Write([]byte(`{"id":"p-1","quantidade":0}`)) // bug: deveria ser 2
		default:
			w.WriteHeader(404)
		}
	}))
}

func TestRunnerFluxoCompleto(t *testing.T) {
	srv := servidor()
	defer srv.Close()
	dir := t.TempDir()
	spec := filepath.Join(dir, "pedidos.api.json")
	os.WriteFile(spec, []byte(`{
	  "nome": "pedidos", "ambiente": "local",
	  "cabecalhos": {"Authorization": "Bearer {{env.TOKEN_API}}"},
	  "passos": [
	    {"nome": "saúde", "caminho": "/saude", "espera": {"json": {"$.status": "ok"}, "cabecalho": {"content-type": "~json"}}},
	    {"cenario": "criar e ler pedido", "nome": "cria", "metodo": "POST", "caminho": "/pedidos", "json": {"sku": "A", "qtd": 2},
	     "espera": {"status": 201, "tipo": {"$.id": "string"}}, "captura": {"id": "$.id"}},
	    {"cenario": "criar e ler pedido", "nome": "lê", "caminho": "/pedidos/{{id}}", "espera": {"json": {"$.quantidade": 2}}}
	  ]}`), 0o644)
	cfg := config.Padrao()
	cfg.Ambientes = []config.Ambiente{{Nome: "local", URL: srv.URL, Permitido: true, PermiteEscrita: true}}
	s, _ := nucleo.NovaRodada(filepath.Join(dir, ".qa"), nucleo.Rodada{Titulo: "api"})
	env := func(k string) string { return map[string]string{"TOKEN_API": "segredo-super-123"}[k] }
	res, err := Runner{Cfg: cfg, Env: env}.Executar(s, spec)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 2 || res[0].Status != nucleo.Passou || res[1].Status != nucleo.Falhou || len(res[1].Trocas) != 2 {
		t.Fatalf("%+v", res)
	}
	ev := s.Estado.Execucao(res[1].Execucao).Evidencias[0]
	b, _ := os.ReadFile(filepath.Join(s.Pasta, ev.Caminho))
	if strings.Contains(string(b), "segredo-super-123") {
		t.Fatal("segredo vazou para a evidência")
	}
	if !strings.Contains(string(b), "/pedidos/p-1") {
		t.Fatal("captura não interpolou")
	}
}

func TestRunnerRecusaEscritaEAmbienteNaoDeclarado(t *testing.T) {
	srv := servidor()
	defer srv.Close()
	dir := t.TempDir()
	spec := filepath.Join(dir, "s.json")
	os.WriteFile(spec, []byte(`{"nome":"x","ambiente":"hml","passos":[{"nome":"apaga","metodo":"DELETE","caminho":"/pedidos/1"}]}`), 0o644)
	cfg := config.Padrao()
	cfg.Ambientes = []config.Ambiente{{Nome: "hml", URL: srv.URL, Permitido: true}}
	s, _ := nucleo.NovaRodada(filepath.Join(dir, ".qa"), nucleo.Rodada{Titulo: "api"})
	if _, err := (Runner{Cfg: cfg}).Executar(s, spec); err == nil || !strings.Contains(err.Error(), "PermiteEscrita") {
		t.Fatal("DELETE em ambiente só leitura passou:", err)
	}
	os.WriteFile(spec, []byte(`{"nome":"x","url":"https://producao.exemplo.com","passos":[{"nome":"lê","caminho":"/"}]}`), 0o644)
	if _, err := (Runner{Cfg: cfg}).Executar(s, spec); err == nil {
		t.Fatal("host não declarado foi aceito")
	}
}

func TestServicoForaDoArEhBloqueado(t *testing.T) {
	srv := servidor()
	url := srv.URL
	srv.Close()
	dir := t.TempDir()
	spec := filepath.Join(dir, "s.json")
	os.WriteFile(spec, []byte(`{"nome":"x","url":"`+url+`","passos":[{"nome":"saúde","caminho":"/saude"}]}`), 0o644)
	cfg := config.Padrao()
	cfg.Ambientes = []config.Ambiente{{Nome: "local", URL: url, Permitido: true}}
	s, _ := nucleo.NovaRodada(filepath.Join(dir, ".qa"), nucleo.Rodada{Titulo: "api"})
	res, err := (Runner{Cfg: cfg}).Executar(s, spec)
	if err != nil || res[0].Status != nucleo.Bloqueado {
		t.Fatalf("%+v %v", res, err)
	}
}
