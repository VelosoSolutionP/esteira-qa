package importar

import (
	"testing"

	"github.com/VelosoSolutionP/esteira-qa/internal/nucleo"
)

func sessao(t *testing.T) *nucleo.Sessao {
	s, err := nucleo.NovaRodada(t.TempDir(), nucleo.Rodada{Titulo: "ci"})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestTRXComCenarioPlanejadoEAnexo(t *testing.T) {
	s := sessao(t)
	s.AdicionarCenario(nucleo.Cenario{Titulo: "hotfix volta para dev"}) // CEN-001
	r, err := Importar(s, "testdata/resultado.trx", Opcoes{Formato: "trx", CriarCenarios: true, Config: "linux-x64"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Casos != 3 || r.Novas != 3 || r.Criados != 2 {
		t.Fatalf("%+v", r)
	}
	st, ult := s.Estado.Situacao("CEN-001")
	if st != nucleo.Falhou || len(ult[0].Evidencias) != 3 { // trecho + trx + print.png
		t.Fatalf("status=%s evidencias=%d", st, len(ult[0].Evidencias))
	}
	// reimportar não duplica
	r2, _ := Importar(s, "testdata/resultado.trx", Opcoes{Formato: "trx", CriarCenarios: true, Config: "linux-x64"})
	if r2.Novas != 0 || r2.Repetidas != 3 || len(s.Estado.Execucoes) != 3 {
		t.Fatalf("%+v execs=%d", r2, len(s.Estado.Execucoes))
	}
	if p := s.Auditar(""); len(p) != 0 {
		t.Fatal(p)
	}
}

func TestJUnitGoTestPlaywright(t *testing.T) {
	casos := map[string]int{"junit": 3, "gotest": 2, "playwright": 3}
	arqs := map[string]string{"junit": "testdata/junit.xml", "gotest": "testdata/gotest.jsonl", "playwright": "testdata/playwright.json"}
	for f, n := range casos {
		s := sessao(t)
		r, err := Importar(s, arqs[f], Opcoes{Formato: f, CriarCenarios: true})
		if err != nil || r.Casos != n || r.Novas != n {
			t.Fatalf("%s: %+v %v", f, r, err)
		}
	}
	s := sessao(t)
	Importar(s, arqs["playwright"], Opcoes{Formato: "playwright", CriarCenarios: true})
	m := nucleo.Calcular(s.Estado)
	if len(m.Cenarios) != 1 || m.Cenarios[0].Status != nucleo.Falhou || len(m.Cenarios[0].PorConfig) != 3 || len(m.Instaveis) != 1 {
		t.Fatalf("%+v", m.Cenarios)
	}
}

func TestSemCriarCenariosIgnoraDesconhecidos(t *testing.T) {
	s := sessao(t)
	r, _ := Importar(s, "testdata/junit.xml", Opcoes{Formato: "junit"})
	if r.Novas != 0 || len(r.SemCenario) != 3 {
		t.Fatalf("%+v", r)
	}
}
