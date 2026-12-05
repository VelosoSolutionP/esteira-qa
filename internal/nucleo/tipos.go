// Package nucleo é o domínio da Esteira QA: rodada, requisitos, riscos, cenários, execuções,
// achados e evidências. Toda mudança passa por aqui e vira um evento no registro encadeado.
package nucleo

type Status string

const (
	Passou       Status = "passou"
	Falhou       Status = "falhou"
	Bloqueado    Status = "bloqueado"
	Pulado       Status = "pulado"
	NaoExecutado Status = "nao_executado"
)

// gravidade ordena status para consolidar várias configurações: o pior vence.
var gravidade = map[Status]int{Falhou: 4, Bloqueado: 3, Passou: 2, Pulado: 1, NaoExecutado: 0}

func StatusValido(s Status) bool { _, ok := gravidade[s]; return ok && s != NaoExecutado }

type Rodada struct {
	ID       string `json:"id"`
	Titulo   string `json:"titulo"`
	Fonte    string `json:"fonte,omitempty"`
	Ambiente string `json:"ambiente,omitempty"`
	Commit   string `json:"commit,omitempty"`
	Branch   string `json:"branch,omitempty"`
	CriadaEm string `json:"criadaEm"`
}

type Requisito struct {
	ID        string `json:"id"`
	Texto     string `json:"texto"`
	Origem    string `json:"origem,omitempty"`
	Ausencia  bool   `json:"ausencia,omitempty"` // "não deve acontecer": pede mais de um caminho/configuração
	Impressao string `json:"impressao"`
}

type Risco struct {
	ID            string   `json:"id"`
	Texto         string   `json:"texto"`
	Impacto       int      `json:"impacto"`       // 1 baixo, 2 médio, 3 alto
	Probabilidade int      `json:"probabilidade"` // 1 baixa, 2 média, 3 alta
	RequisitoIDs  []string `json:"requisitoIds,omitempty"`
	Impressao     string   `json:"impressao"`
}

func (r Risco) Nivel() string {
	switch p := r.Impacto * r.Probabilidade; {
	case p >= 6:
		return "alto"
	case p >= 3:
		return "medio"
	default:
		return "baixo"
	}
}

type Cenario struct {
	ID           string   `json:"id"`
	Titulo       string   `json:"titulo"`
	Tipo         string   `json:"tipo,omitempty"`   // funcional, negativo, borda, seguranca, regressao, e2e
	Camada       string   `json:"camada,omitempty"` // unidade, api, web, mobile, manual
	Chave        string   `json:"chave,omitempty"`  // casa resultados importados (classe::nome do teste)
	Passos       []string `json:"passos,omitempty"`
	Esperado     string   `json:"esperado,omitempty"`
	RequisitoIDs []string `json:"requisitoIds,omitempty"`
	RiscoIDs     []string `json:"riscoIds,omitempty"`
	Automatizado bool     `json:"automatizado,omitempty"`
	Impressao    string   `json:"impressao"`
}

type Evidencia struct {
	Nome    string `json:"nome"`
	SHA256  string `json:"sha256"`
	Bytes   int64  `json:"bytes"`
	Tipo    string `json:"tipo,omitempty"` // mime
	Caminho string `json:"caminho"`        // relativo à pasta de estado
}

type Execucao struct {
	ID         string      `json:"id"`
	CenarioID  string      `json:"cenarioId"`
	Status     Status      `json:"status"`
	Config     string      `json:"config,omitempty"` // navegador, dispositivo, runtime
	Executor   string      `json:"executor"`         // manual, api, junit, trx, gotest, playwright
	Referencia string      `json:"referencia,omitempty"`
	DuracaoMs  int64       `json:"duracaoMs,omitempty"`
	Notas      string      `json:"notas,omitempty"`
	Instavel   bool        `json:"instavel,omitempty"`
	Evidencias []Evidencia `json:"evidencias,omitempty"`
	Em         string      `json:"em"`
	Impressao  string      `json:"impressao"`
}

type TipoAchado string

const (
	Defeito  TipoAchado = "defeito"
	RiscoObs TipoAchado = "risco"
	Duvida   TipoAchado = "duvida"
	Melhoria TipoAchado = "melhoria"
	Ambiente TipoAchado = "ambiente"
)

var Severidades = []string{"critica", "alta", "media", "baixa"}
var Prioridades = []string{"P1", "P2", "P3"}

type Achado struct {
	ID               string     `json:"id"`
	Tipo             TipoAchado `json:"tipo"`
	Titulo           string     `json:"titulo"`
	Descricao        string     `json:"descricao,omitempty"`
	Severidade       string     `json:"severidade,omitempty"`
	Prioridade       string     `json:"prioridade,omitempty"`
	JustSeveridade   string     `json:"justSeveridade,omitempty"`
	JustPrioridade   string     `json:"justPrioridade,omitempty"`
	Esperado         string     `json:"esperado,omitempty"`
	Obtido           string     `json:"obtido,omitempty"`
	Seguranca        bool       `json:"seguranca,omitempty"`
	Referencia       string     `json:"referencia,omitempty"` // ex.: OWASP A01, issue externa
	CenarioIDs       []string   `json:"cenarioIds,omitempty"`
	ExecucaoIDs      []string   `json:"execucaoIds,omitempty"`
	RequisitoIDs     []string   `json:"requisitoIds,omitempty"`
	Aberto           bool       `json:"aberto"`
	MotivoFechamento string     `json:"motivoFechamento,omitempty"`
	Impressao        string     `json:"impressao"`
}

// ClasseSeguranca gradua um achado de segurança pelo que foi demonstrado.
func (a Achado) ClasseSeguranca() string {
	if !a.Seguranca {
		return ""
	}
	switch a.Tipo {
	case Defeito:
		return "vulnerabilidade"
	case RiscoObs:
		return "exposicao"
	default:
		return "suspeita"
	}
}
