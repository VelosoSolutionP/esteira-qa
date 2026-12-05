package nucleo

import "math"

// Metricas é a ÚNICA origem de números da Esteira QA. Relatório, portão, API e painel só formatam isto;
// a auditoria recalcula e compara com o que foi publicado.
type Metricas struct {
	Rodada              Rodada             `json:"rodada"`
	Cabeca              string             `json:"cabeca"`
	Totais              Totais             `json:"totais"`
	PorStatus           map[Status]int     `json:"porStatus"`
	Executados          int                `json:"executados"`
	TaxaAprovacao       *float64           `json:"taxaAprovacao"`
	TaxaExecucao        *float64           `json:"taxaExecucao"`
	Cobertura           *float64           `json:"cobertura"`
	Requisitos          []ReqSituacao      `json:"requisitos"`
	Cenarios            []CenSituacao      `json:"cenarios"`
	DefeitosAbertos     map[string]int     `json:"defeitosAbertos"`
	AchadosPorTipo      map[TipoAchado]int `json:"achadosPorTipo"`
	Seguranca           map[string]int     `json:"seguranca"`
	FalhasSemTriagem    []string           `json:"falhasSemTriagem"`
	Bloqueios           []Bloqueio         `json:"bloqueios"`
	Instaveis           []string           `json:"instaveis"`
	RiscosAltosSemTeste []string           `json:"riscosAltosSemTeste"`
	AusenciaRasa        []string           `json:"ausenciaRasa"`
	Veredito            string             `json:"veredito"`
}

type Totais struct {
	Requisitos int `json:"requisitos"`
	Riscos     int `json:"riscos"`
	Cenarios   int `json:"cenarios"`
	Execucoes  int `json:"execucoes"`
	Achados    int `json:"achados"`
	Evidencias int `json:"evidencias"`
}

type ReqSituacao struct {
	ID       string   `json:"id"`
	Texto    string   `json:"texto"`
	Cenarios []string `json:"cenarios"`
	Situacao string   `json:"situacao"` // sem_cenario, planejado, parcial, verificado, falhando
}

type CenSituacao struct {
	ID         string            `json:"id"`
	Titulo     string            `json:"titulo"`
	Tipo       string            `json:"tipo,omitempty"`
	Camada     string            `json:"camada,omitempty"`
	Status     Status            `json:"status"`
	PorConfig  map[string]Status `json:"porConfig,omitempty"`
	Evidencias int               `json:"evidencias"`
	Achados    []string          `json:"achados,omitempty"`
	Requisitos []string          `json:"requisitos,omitempty"`
}

type Bloqueio struct {
	Cenario string `json:"cenario"`
	Motivo  string `json:"motivo"`
}

const (
	VereditoSemEvidencia = "sem_evidencia"
	VereditoNaoPronto    = "nao_pronto"
	VereditoRessalvas    = "pronto_com_ressalvas"
	VereditoPronto       = "pronto"
)

func Calcular(e *Estado) Metricas {
	m := Metricas{
		Rodada: e.Rodada, Cabeca: e.Cabeca,
		PorStatus:        map[Status]int{Passou: 0, Falhou: 0, Bloqueado: 0, Pulado: 0, NaoExecutado: 0},
		DefeitosAbertos:  map[string]int{"critica": 0, "alta": 0, "media": 0, "baixa": 0},
		AchadosPorTipo:   map[TipoAchado]int{Defeito: 0, RiscoObs: 0, Duvida: 0, Melhoria: 0, Ambiente: 0},
		Seguranca:        map[string]int{"suspeita": 0, "exposicao": 0, "vulnerabilidade": 0},
		FalhasSemTriagem: []string{}, Bloqueios: []Bloqueio{}, Instaveis: []string{},
		RiscosAltosSemTeste: []string{}, AusenciaRasa: []string{},
	}
	evid := map[string]bool{}
	for _, x := range e.Execucoes {
		for _, ev := range x.Evidencias {
			evid[ev.SHA256] = true
		}
	}
	m.Totais = Totais{len(e.Requisitos), len(e.Riscos), len(e.Cenarios), len(e.Execucoes), len(e.Achados), len(evid)}

	status := map[string]Status{}
	for _, c := range e.Cenarios {
		st, ultimas := e.Situacao(c.ID)
		status[c.ID] = st
		m.PorStatus[st]++
		cs := CenSituacao{ID: c.ID, Titulo: c.Titulo, Tipo: c.Tipo, Camada: c.Camada, Status: st, Requisitos: c.RequisitoIDs}
		if len(ultimas) > 0 {
			cs.PorConfig = map[string]Status{}
		}
		instavel := false
		for _, x := range ultimas {
			cfg := x.Config
			if cfg == "" {
				cfg = "padrão"
			}
			cs.PorConfig[cfg] = x.Status
			cs.Evidencias += len(x.Evidencias)
			instavel = instavel || x.Instavel
			if x.Status == Bloqueado && st == Bloqueado {
				m.Bloqueios = append(m.Bloqueios, Bloqueio{c.ID, x.Notas})
			}
		}
		if instavel {
			m.Instaveis = append(m.Instaveis, c.ID)
		}
		ach := e.AchadosDoCenario(c.ID)
		for _, a := range ach {
			cs.Achados = append(cs.Achados, a.ID)
		}
		if st == Falhou && len(ach) == 0 {
			m.FalhasSemTriagem = append(m.FalhasSemTriagem, c.ID)
		}
		m.Cenarios = append(m.Cenarios, cs)
	}
	m.Executados = m.PorStatus[Passou] + m.PorStatus[Falhou]
	if m.Executados > 0 {
		m.TaxaAprovacao = pct(m.PorStatus[Passou], m.Executados)
	}
	if len(e.Cenarios) > 0 {
		m.TaxaExecucao = pct(m.Executados, len(e.Cenarios))
	}

	exercitados := 0
	for _, r := range e.Requisitos {
		rs := ReqSituacao{ID: r.ID, Texto: r.Texto, Cenarios: []string{}}
		exec, falha, configs := 0, false, map[string]bool{}
		for _, c := range e.Cenarios {
			if !contem(c.RequisitoIDs, r.ID) {
				continue
			}
			rs.Cenarios = append(rs.Cenarios, c.ID)
			if st := status[c.ID]; st == Passou || st == Falhou {
				exec++
				falha = falha || st == Falhou
				_, ult := e.Situacao(c.ID)
				for _, x := range ult {
					configs[c.ID+"|"+x.Config] = true
				}
			}
		}
		switch {
		case len(rs.Cenarios) == 0:
			rs.Situacao = "sem_cenario"
		case exec == 0:
			rs.Situacao = "planejado"
		case falha:
			rs.Situacao = "falhando"
		case exec < len(rs.Cenarios):
			rs.Situacao = "parcial"
		default:
			rs.Situacao = "verificado"
		}
		if exec > 0 {
			exercitados++
		}
		// "não deve acontecer" provado por um único caminho é fraco: avisa.
		if r.Ausencia && exec > 0 && len(configs) < 2 {
			m.AusenciaRasa = append(m.AusenciaRasa, r.ID)
		}
		m.Requisitos = append(m.Requisitos, rs)
	}
	if len(e.Requisitos) > 0 {
		m.Cobertura = pct(exercitados, len(e.Requisitos))
	}

	for _, a := range e.Achados {
		m.AchadosPorTipo[a.Tipo]++
		if a.Tipo == Defeito && a.Aberto {
			m.DefeitosAbertos[a.Severidade]++
		}
		if cl := a.ClasseSeguranca(); cl != "" {
			m.Seguranca[cl]++
		}
	}
	for _, r := range e.Riscos {
		if r.Nivel() != "alto" {
			continue
		}
		testado := false
		for _, c := range e.Cenarios {
			if contem(c.RiscoIDs, r.ID) && (status[c.ID] == Passou || status[c.ID] == Falhou) {
				testado = true
			}
		}
		if !testado {
			m.RiscosAltosSemTeste = append(m.RiscosAltosSemTeste, r.ID)
		}
	}

	switch {
	case m.Executados == 0:
		m.Veredito = VereditoSemEvidencia
	case m.DefeitosAbertos["critica"]+m.DefeitosAbertos["alta"] > 0 || m.PorStatus[Bloqueado] > 0 || len(m.FalhasSemTriagem) > 0:
		m.Veredito = VereditoNaoPronto
	case m.PorStatus[Falhou] > 0 || m.PorStatus[NaoExecutado] > 0 || (m.Cobertura != nil && *m.Cobertura < 100) || len(m.RiscosAltosSemTeste) > 0:
		m.Veredito = VereditoRessalvas
	default:
		m.Veredito = VereditoPronto
	}
	return m
}

func pct(a, b int) *float64 {
	v := math.Round(float64(a)/float64(b)*1000) / 10
	return &v
}
