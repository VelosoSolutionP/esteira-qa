package painel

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

func TestEnviarEServir(t *testing.T) {
	dados := t.TempDir()
	srv := httptest.NewServer(Servidor{Dados: dados, Local: config.Padrao(), Token: "t0k3n"}.Rotas())
	defer srv.Close()

	s, _ := nucleo.NovaRodada(filepath.Join(t.TempDir(), ".qa"), nucleo.Rodada{Titulo: "ci main"})
	c, _ := s.AdicionarCenario(nucleo.Cenario{Titulo: "login"})
	ev := filepath.Join(t.TempDir(), "print.png")
	os.WriteFile(ev, []byte("png"), 0o644)
	s.RegistrarExecucao(nucleo.NovaExecucao{CenarioID: c.ID, Status: nucleo.Passou, Arquivos: []string{ev}})

	if err := Enviar(s, "loja", srv.URL, "errado", config.Padrao().Portao); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatal("token errado aceito:", err)
	}
	if err := Enviar(s, "loja", srv.URL, "t0k3n", config.Padrao().Portao); err != nil {
		t.Fatal(err)
	}
	if err := Enviar(s, "loja", srv.URL, "t0k3n", config.Padrao().Portao); err != nil {
		t.Fatal("reenvio idempotente falhou:", err)
	}

	get := func(caminho string, token string) *http.Response {
		req, _ := http.NewRequest("GET", srv.URL+caminho, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		r, _ := http.DefaultClient.Do(req)
		return r
	}
	if r := get("/api/projetos", ""); r.StatusCode != 401 {
		t.Fatal("leitura sem token", r.StatusCode)
	}
	var rs []Resumo
	json.NewDecoder(get("/api/projetos/loja/rodadas", "t0k3n").Body).Decode(&rs)
	if len(rs) != 1 || !rs[0].Aprovado || !rs[0].Integra {
		t.Fatalf("%+v", rs)
	}
	e := s.Estado.Execucoes[0].Evidencias[0]
	if r := get("/api/projetos/loja/"+e.Caminho, "t0k3n"); r.StatusCode != 200 {
		t.Fatal("evidência", r.StatusCode)
	}
	if r := get("/api/projetos/loja/evidencias/../../../etc/passwd", "t0k3n"); r.StatusCode == 200 {
		t.Fatal("travessia de caminho")
	}

	// rodada adulterada é recusada
	os.Chmod(filepath.Join(s.Pasta, e.Caminho), 0o644)
	os.WriteFile(filepath.Join(s.Pasta, e.Caminho), []byte("outro"), 0o644)
	if err := Enviar(s, "loja", srv.URL, "t0k3n", config.Padrao().Portao); err == nil || !strings.Contains(err.Error(), "422") {
		t.Fatal("rodada adulterada aceita:", err)
	}
}
