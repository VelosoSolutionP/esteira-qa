package nucleo

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/VelosoSolutionP/esteira-qa/internal/registro"
)

const (
	evRodada    = "rodada.criada"
	evRequisito = "requisito.adicionado"
	evRisco     = "risco.adicionado"
	evCenario   = "cenario.adicionado"
	evExecucao  = "execucao.registrada"
	evAchado    = "achado.registrado"
	evFechado   = "achado.fechado"
)

// Estado é sempre derivado do livro: nunca é gravado. IDs são atribuídos aqui, na ordem dos
// eventos, então escritores concorrentes não disputam numeração; repetidos (mesma impressão) são ignorados.
type Estado struct {
	Rodada     Rodada      `json:"rodada"`
	Requisitos []Requisito `json:"requisitos"`
	Riscos     []Risco     `json:"riscos"`
	Cenarios   []Cenario   `json:"cenarios"`
	Execucoes  []Execucao  `json:"execucoes"`
	Achados    []Achado    `json:"achados"`
	Cabeca     string      `json:"cabeca"`
	vistos     map[string]string
}

type fechamento struct {
	ID     string `json:"id"`
	Motivo string `json:"motivo"`
}

func Reconstruir(l *registro.Livro) (*Estado, error) {
	e := &Estado{vistos: map[string]string{}, Cabeca: l.Cabeca()}
	for _, ev := range l.Eventos {
		if err := e.aplicar(ev); err != nil {
			return nil, fmt.Errorf("evento %d (%s): %w", ev.Seq, ev.Tipo, err)
		}
	}
	return e, nil
}

func (e *Estado) novo(prefixo, impressao string, n int) (string, bool) {
	k := prefixo + ":" + impressao
	if _, ok := e.vistos[k]; ok {
		return "", false
	}
	id := fmt.Sprintf("%s-%03d", prefixo, n+1)
	e.vistos[k] = id
	return id, true
}

func (e *Estado) aplicar(ev registro.Evento) error {
	switch ev.Tipo {
	case evRodada:
		return json.Unmarshal(ev.Dados, &e.Rodada)
	case evRequisito:
		var v Requisito
		if err := json.Unmarshal(ev.Dados, &v); err != nil {
			return err
		}
		if id, ok := e.novo("REQ", v.Impressao, len(e.Requisitos)); ok {
			v.ID = id
			e.Requisitos = append(e.Requisitos, v)
		}
	case evRisco:
		var v Risco
		if err := json.Unmarshal(ev.Dados, &v); err != nil {
			return err
		}
		if id, ok := e.novo("RSC", v.Impressao, len(e.Riscos)); ok {
			v.ID = id
			e.Riscos = append(e.Riscos, v)
		}
	case evCenario:
		var v Cenario
		if err := json.Unmarshal(ev.Dados, &v); err != nil {
			return err
		}
		if id, ok := e.novo("CEN", v.Impressao, len(e.Cenarios)); ok {
			v.ID = id
			e.Cenarios = append(e.Cenarios, v)
		}
	case evExecucao:
		var v Execucao
		if err := json.Unmarshal(ev.Dados, &v); err != nil {
			return err
		}
		if id, ok := e.novo("EXE", v.Impressao, len(e.Execucoes)); ok {
			v.ID = id
			if v.Em == "" {
				v.Em = ev.Em
			}
			e.Execucoes = append(e.Execucoes, v)
		}
	case evAchado:
		var v Achado
		if err := json.Unmarshal(ev.Dados, &v); err != nil {
			return err
		}
		if id, ok := e.novo("ACH", v.Impressao, len(e.Achados)); ok {
			v.ID = id
			v.Aberto = true
			e.Achados = append(e.Achados, v)
		}
	case evFechado:
		var f fechamento
		if err := json.Unmarshal(ev.Dados, &f); err != nil {
			return err
		}
		for i := range e.Achados {
			if e.Achados[i].ID == f.ID {
				e.Achados[i].Aberto = false
				e.Achados[i].MotivoFechamento = f.Motivo
			}
		}
	default:
		return fmt.Errorf("tipo de evento desconhecido")
	}
	return nil
}

func (e *Estado) Requisito(id string) *Requisito {
	for i := range e.Requisitos {
		if e.Requisitos[i].ID == id {
			return &e.Requisitos[i]
		}
	}
	return nil
}

func (e *Estado) Risco(id string) *Risco {
	for i := range e.Riscos {
		if e.Riscos[i].ID == id {
			return &e.Riscos[i]
		}
	}
	return nil
}

func (e *Estado) Cenario(id string) *Cenario {
	for i := range e.Cenarios {
		if strings.EqualFold(e.Cenarios[i].ID, id) {
			return &e.Cenarios[i]
		}
	}
	return nil
}

func (e *Estado) CenarioPorChave(chave string) *Cenario {
	for i := range e.Cenarios {
		if e.Cenarios[i].Chave != "" && e.Cenarios[i].Chave == chave {
			return &e.Cenarios[i]
		}
	}
	return nil
}

func (e *Estado) Execucao(id string) *Execucao {
	for i := range e.Execucoes {
		if e.Execucoes[i].ID == id {
			return &e.Execucoes[i]
		}
	}
	return nil
}

func (e *Estado) Achado(id string) *Achado {
	for i := range e.Achados {
		if e.Achados[i].ID == id {
			return &e.Achados[i]
		}
	}
	return nil
}

func (e *Estado) porImpressao(prefixo, impressao string) string {
	return e.vistos[prefixo+":"+impressao]
}

// Situacao consolida o cenário: a última execução de cada configuração, e o pior status entre elas.
// Uma falha no Firefox não some porque o Chromium passou depois.
func (e *Estado) Situacao(cenarioID string) (Status, []Execucao) {
	ultimas := map[string]Execucao{}
	for _, x := range e.Execucoes {
		if x.CenarioID == cenarioID {
			ultimas[x.Config] = x // eventos estão em ordem: o último sobrescreve
		}
	}
	if len(ultimas) == 0 {
		return NaoExecutado, nil
	}
	lista := make([]Execucao, 0, len(ultimas))
	for _, x := range ultimas {
		lista = append(lista, x)
	}
	sort.Slice(lista, func(i, j int) bool { return lista[i].Config < lista[j].Config })
	pior := NaoExecutado
	for _, x := range lista {
		if gravidade[x.Status] > gravidade[pior] {
			pior = x.Status
		}
	}
	return pior, lista
}

// AchadosDoCenario lista achados ligados ao cenário (diretamente ou por uma execução dele).
func (e *Estado) AchadosDoCenario(cenarioID string) []Achado {
	var out []Achado
	for _, a := range e.Achados {
		if contem(a.CenarioIDs, cenarioID) {
			out = append(out, a)
		}
	}
	return out
}

func impressao(partes ...string) string {
	h := sha256.Sum256([]byte(strings.Join(partes, "\x1f")))
	return hex.EncodeToString(h[:12])
}

func norm(s string) string { return strings.Join(strings.Fields(strings.ToLower(s)), " ") }

func contem(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func uniao(a, b []string) []string {
	out := append([]string{}, a...)
	for _, x := range b {
		if !contem(out, x) {
			out = append(out, x)
		}
	}
	return out
}
