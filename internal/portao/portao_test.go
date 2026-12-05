package portao

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/VelosoSolutionP/esteira-qa/internal/config"
	"github.com/VelosoSolutionP/esteira-qa/internal/nucleo"
)

func codigos(ms []Motivo) map[string]bool {
	out := map[string]bool{}
	for _, m := range ms {
		out[m.Codigo] = true
	}
	return out
}

func TestPortao(t *testing.T) {
	s, _ := nucleo.NovaRodada(t.TempDir(), nucleo.Rodada{Titulo: "x"})
	p := config.Padrao().Portao
	if d := Avaliar(p, s.Estado, nil); d.Aprovado || !codigos(d.Barreiras)["sem_execucao"] {
		t.Fatal("rodada vazia aprovada", d.Barreiras)
	}
	ev := filepath.Join(t.TempDir(), "e.txt")
	os.WriteFile(ev, []byte("x"), 0o644)
	r, _ := s.AdicionarRequisito(nucleo.Requisito{Texto: "a"})
	s.AdicionarRequisito(nucleo.Requisito{Texto: "b"})
	c, _ := s.AdicionarCenario(nucleo.Cenario{Titulo: "c", RequisitoIDs: []string{r.ID}})
	x, _ := s.RegistrarExecucao(nucleo.NovaExecucao{CenarioID: c.ID, Status: nucleo.Falhou, Arquivos: []string{ev}})
	d := Avaliar(p, s.Estado, nil)
	if k := codigos(d.Barreiras); !k["falha_sem_triagem"] || !k["cobertura"] {
		t.Fatal(d.Barreiras)
	}
	s.RegistrarAchado(nucleo.Achado{Tipo: nucleo.Defeito, Titulo: "t", Severidade: "critica", Prioridade: "P1", JustSeveridade: "a", JustPrioridade: "b",
		Esperado: "e", Obtido: "o", ExecucaoIDs: []string{x.ID}})
	p.CoberturaMinima = 50
	d = Avaliar(p, s.Estado, nil)
	if k := codigos(d.Barreiras); !k["defeitos_critica"] || k["falha_sem_triagem"] || k["cobertura"] || len(d.Barreiras) != 1 {
		t.Fatal(d.Barreiras)
	}
	s.FecharAchado("ACH-001", "corrigido no PR #12")
	p.MaxDefeitosCriticos = 0
	if d = Avaliar(p, s.Estado, []nucleo.Problema{{Codigo: "corrente", Mensagem: "x"}}); d.Aprovado || !codigos(d.Barreiras)["integridade"] {
		t.Fatal("auditoria quebrada não barrou")
	}
	if d = Avaliar(p, s.Estado, nil); !d.Aprovado {
		t.Fatal(d.Barreiras)
	}
}
