// Package portao decide se a rodada pode seguir na esteira, a partir das métricas e da [Portao] do qa.ini.
package portao

import (
	"fmt"
	"strings"

	"github.com/VelosoSolutionP/esteira-qa/internal/config"
	"github.com/VelosoSolutionP/esteira-qa/internal/nucleo"
)

type Motivo struct {
	Codigo   string   `json:"codigo"`
	Mensagem string   `json:"mensagem"`
	Itens    []string `json:"itens,omitempty"`
}

type Decisao struct {
	Aprovado  bool            `json:"aprovado"`
	Barreiras []Motivo        `json:"barreiras"`
	Avisos    []Motivo        `json:"avisos"`
	Metricas  nucleo.Metricas `json:"metricas"`
}

func Avaliar(p config.Portao, e *nucleo.Estado, auditoria []nucleo.Problema) Decisao {
	m := nucleo.Calcular(e)
	d := Decisao{Metricas: m, Barreiras: []Motivo{}, Avisos: []Motivo{}}
	barrar := func(c, msg string, itens ...string) { d.Barreiras = append(d.Barreiras, Motivo{c, msg, itens}) }
	avisar := func(c, msg string, itens ...string) { d.Avisos = append(d.Avisos, Motivo{c, msg, itens}) }

	if len(auditoria) > 0 {
		var itens []string
		for _, a := range auditoria {
			itens = append(itens, a.Mensagem)
		}
		barrar("integridade", "o registro ou as evidências não passaram na auditoria", itens...)
	}
	if p.ExigirExecucao && m.Executados == 0 {
		barrar("sem_execucao", "nenhum cenário foi executado com evidência")
	}
	limite := func(sev string, max int) {
		if n := m.DefeitosAbertos[sev]; max >= 0 && n > max {
			barrar("defeitos_"+sev, fmt.Sprintf("%d defeito(s) de severidade %s aberto(s); o máximo é %d", n, sev, max), defeitosDe(e, sev)...)
		}
	}
	limite("critica", p.MaxDefeitosCriticos)
	limite("alta", p.MaxDefeitosAltos)
	limite("media", p.MaxDefeitosMedios)

	if len(m.FalhasSemTriagem) > 0 {
		msg := "cenário(s) falharam sem achado classificado (defeito, ambiente, dúvida...): use 'eqa achado'"
		if p.FalhaSemTriagem == "avisar" {
			avisar("falha_sem_triagem", msg, m.FalhasSemTriagem...)
		} else {
			barrar("falha_sem_triagem", msg, m.FalhasSemTriagem...)
		}
	}
	if n := m.PorStatus[nucleo.Bloqueado]; n > 0 {
		var itens []string
		for _, b := range m.Bloqueios {
			itens = append(itens, b.Cenario+": "+b.Motivo)
		}
		if p.PermitirBloqueados {
			avisar("bloqueados", fmt.Sprintf("%d cenário(s) bloqueado(s)", n), itens...)
		} else {
			barrar("bloqueados", fmt.Sprintf("%d cenário(s) bloqueado(s)", n), itens...)
		}
	}
	if n := m.PorStatus[nucleo.NaoExecutado]; n > 0 {
		itens := cenariosCom(m, nucleo.NaoExecutado)
		if p.PermitirNaoExecutados {
			avisar("nao_executados", fmt.Sprintf("%d cenário(s) planejado(s) e não executado(s)", n), itens...)
		} else {
			barrar("nao_executados", fmt.Sprintf("%d cenário(s) planejado(s) e não executado(s)", n), itens...)
		}
	}
	if m.Cobertura != nil && *m.Cobertura < float64(p.CoberturaMinima) {
		var itens []string
		for _, r := range m.Requisitos {
			if r.Situacao == "sem_cenario" || r.Situacao == "planejado" {
				itens = append(itens, r.ID+": "+r.Texto)
			}
		}
		barrar("cobertura", fmt.Sprintf("cobertura de requisitos %.1f%% abaixo do mínimo %d%%", *m.Cobertura, p.CoberturaMinima), itens...)
	}
	if p.AprovacaoMinima > 0 && m.TaxaAprovacao != nil && *m.TaxaAprovacao < float64(p.AprovacaoMinima) {
		barrar("aprovacao", fmt.Sprintf("taxa de aprovação %.1f%% abaixo do mínimo %d%%", *m.TaxaAprovacao, p.AprovacaoMinima))
	}
	if len(m.RiscosAltosSemTeste) > 0 {
		avisar("riscos_altos", "risco(s) alto(s) sem cenário executado", m.RiscosAltosSemTeste...)
	}
	if len(m.Instaveis) > 0 {
		avisar("instaveis", "cenário(s) instável(is) (passou só na nova tentativa)", m.Instaveis...)
	}
	if len(m.AusenciaRasa) > 0 {
		avisar("ausencia_rasa", "requisito(s) de \"não deve acontecer\" provados por um único caminho/configuração", m.AusenciaRasa...)
	}
	d.Aprovado = len(d.Barreiras) == 0
	return d
}

func defeitosDe(e *nucleo.Estado, sev string) []string {
	var out []string
	for _, a := range e.Achados {
		if a.Tipo == nucleo.Defeito && a.Aberto && a.Severidade == sev {
			out = append(out, fmt.Sprintf("%s [%s] %s (%s)", a.ID, a.Prioridade, a.Titulo, strings.Join(a.CenarioIDs, ", ")))
		}
	}
	return out
}

func cenariosCom(m nucleo.Metricas, st nucleo.Status) []string {
	var out []string
	for _, c := range m.Cenarios {
		if c.Status == st {
			out = append(out, c.ID+": "+c.Titulo)
		}
	}
	return out
}
