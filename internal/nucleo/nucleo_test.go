package nucleo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func nova(t *testing.T) *Sessao {
	t.Helper()
	s, err := NovaRodada(t.TempDir(), Rodada{Titulo: "Checkout"})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func evid(t *testing.T, conteudo string) string {
	p := filepath.Join(t.TempDir(), "log.txt")
	os.WriteFile(p, []byte(conteudo), 0o644)
	return p
}

func TestIdempotenteEIDsSequenciais(t *testing.T) {
	s := nova(t)
	a, _ := s.AdicionarRequisito(Requisito{Texto: "Cupom vencido é recusado"})
	b, _ := s.AdicionarRequisito(Requisito{Texto: "  cupom VENCIDO é recusado "})
	c, _ := s.AdicionarRequisito(Requisito{Texto: "Frete grátis acima de 200"})
	if a.ID != "REQ-001" || !a.Criado || b.ID != "REQ-001" || b.Criado || c.ID != "REQ-002" {
		t.Fatalf("a=%v b=%v c=%v", a, b, c)
	}
	if len(s.Livro.Eventos) != 3 { // rodada + 2 requisitos
		t.Fatalf("repetido gerou evento: %d", len(s.Livro.Eventos))
	}
}

func TestPoliticaDeEvidencia(t *testing.T) {
	s := nova(t)
	c, _ := s.AdicionarCenario(Cenario{Titulo: "pagar com pix"})
	if _, err := s.RegistrarExecucao(NovaExecucao{CenarioID: c.ID, Status: Passou}); err == nil {
		t.Fatal("passou sem evidência foi aceito")
	}
	if _, err := s.RegistrarExecucao(NovaExecucao{CenarioID: c.ID, Status: Bloqueado}); err == nil {
		t.Fatal("bloqueado sem motivo foi aceito")
	}
	r, err := s.RegistrarExecucao(NovaExecucao{CenarioID: c.ID, Status: Passou, Arquivos: []string{evid(t, "ok")}})
	if err != nil || r.ID != "EXE-001" {
		t.Fatal(r, err)
	}
	if p := s.Auditar(""); len(p) != 0 {
		t.Fatal(p)
	}
	// adulterar evidência no cofre é detectado
	ev := s.Estado.Execucoes[0].Evidencias[0]
	caminho := filepath.Join(s.Pasta, ev.Caminho)
	os.Chmod(caminho, 0o644)
	os.WriteFile(caminho, []byte("adulterado"), 0o644)
	if p := s.Auditar(""); len(p) != 1 || p[0].Codigo != "evidencia" {
		t.Fatal(p)
	}
}

func TestDefeitoExigeFalhaComprovadaEJustificativas(t *testing.T) {
	s := nova(t)
	c, _ := s.AdicionarCenario(Cenario{Titulo: "login bloqueado"})
	ok, _ := s.RegistrarExecucao(NovaExecucao{CenarioID: c.ID, Status: Passou, Arquivos: []string{evid(t, "a")}})
	base := Achado{Tipo: Defeito, Titulo: "entra com conta bloqueada", Severidade: "alta", Prioridade: "P1",
		JustSeveridade: "acesso indevido", JustPrioridade: "em produção", Esperado: "recusa", Obtido: "entra"}
	d := base
	d.ExecucaoIDs = []string{ok.ID}
	if _, err := s.RegistrarAchado(d); err == nil || !strings.Contains(err.Error(), "falhou") {
		t.Fatal("defeito sem falha aceito:", err)
	}
	fa, _ := s.RegistrarExecucao(NovaExecucao{CenarioID: c.ID, Status: Falhou, Config: "firefox", Arquivos: []string{evid(t, "b")}})
	d.ExecucaoIDs = []string{fa.ID}
	d.JustPrioridade = ""
	if _, err := s.RegistrarAchado(d); err == nil {
		t.Fatal("defeito sem justificativa de prioridade aceito")
	}
	d.JustPrioridade = "em produção"
	r, err := s.RegistrarAchado(d)
	if err != nil || s.Estado.Achado(r.ID).CenarioIDs[0] != c.ID {
		t.Fatal(err)
	}
}

func TestMetricasPiorConfiguracaoEVeredito(t *testing.T) {
	s := nova(t)
	req, _ := s.AdicionarRequisito(Requisito{Texto: "sessão expira", Ausencia: true})
	c, _ := s.AdicionarCenario(Cenario{Titulo: "expira em 15min", RequisitoIDs: []string{req.ID}})
	s.RegistrarExecucao(NovaExecucao{CenarioID: c.ID, Status: Falhou, Config: "firefox", Arquivos: []string{evid(t, "1")}})
	s.RegistrarExecucao(NovaExecucao{CenarioID: c.ID, Status: Passou, Config: "chromium", Arquivos: []string{evid(t, "2")}})
	m := Calcular(s.Estado)
	if m.Cenarios[0].Status != Falhou {
		t.Fatalf("passou no chromium escondeu falha no firefox: %v", m.Cenarios[0])
	}
	if len(m.FalhasSemTriagem) != 1 || m.Veredito != VereditoNaoPronto {
		t.Fatalf("triagem=%v veredito=%s", m.FalhasSemTriagem, m.Veredito)
	}
	if *m.Cobertura != 100 || m.Requisitos[0].Situacao != "falhando" {
		t.Fatal(m.Requisitos)
	}
	if len(m.AusenciaRasa) != 0 { // duas configurações: ok
		t.Fatal(m.AusenciaRasa)
	}
}
