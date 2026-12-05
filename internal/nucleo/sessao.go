package nucleo

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/VelosoSolutionP/esteira-qa/internal/registro"
)

// Sessao é uma rodada aberta para leitura e escrita.
type Sessao struct {
	Pasta  string // pasta de estado (.qa)
	Livro  *registro.Livro
	Estado *Estado
	Cofre  Cofre
}

var ErrSemRodada = errors.New("nenhuma rodada aberta: use 'eqa rodada nova'")

func pastaRodada(pasta, id string) string { return filepath.Join(pasta, "rodadas", id) }

func NovaRodada(pasta string, r Rodada) (*Sessao, error) {
	if strings.TrimSpace(r.Titulo) == "" {
		return nil, errors.New("rodada precisa de título")
	}
	agora := time.Now().UTC()
	r.CriadaEm = agora.Format(time.RFC3339)
	r.ID = agora.Format("20060102-150405") + "-" + slug(r.Titulo)
	dir := pastaRodada(pasta, r.ID)
	if _, err := os.Stat(dir); err == nil {
		return nil, fmt.Errorf("rodada %s já existe", r.ID)
	}
	l, err := registro.Abrir(filepath.Join(dir, "eventos.jsonl"))
	if err != nil {
		return nil, err
	}
	if _, err := l.Anexar(evRodada, r); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(pasta, "atual"), []byte(r.ID+"\n"), 0o600); err != nil {
		return nil, err
	}
	return montar(pasta, l)
}

func Abrir(pasta, id string) (*Sessao, error) {
	if id == "" {
		b, err := os.ReadFile(filepath.Join(pasta, "atual")) // #nosec G304 -- pasta de estado da configuração
		if err != nil {
			return nil, ErrSemRodada
		}
		id = strings.TrimSpace(string(b))
	}
	caminho := filepath.Join(pastaRodada(pasta, id), "eventos.jsonl")
	if _, err := os.Stat(caminho); err != nil {
		return nil, fmt.Errorf("rodada %s não encontrada", id)
	}
	l, err := registro.Abrir(caminho)
	if err != nil {
		return nil, err
	}
	return montar(pasta, l)
}

// ListarRodadas devolve os IDs, da mais nova para a mais antiga.
func ListarRodadas(pasta string) []string {
	ents, _ := os.ReadDir(filepath.Join(pasta, "rodadas"))
	var ids []string
	for _, e := range ents {
		if e.IsDir() {
			ids = append(ids, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(ids)))
	return ids
}

func montar(pasta string, l *registro.Livro) (*Sessao, error) {
	e, err := Reconstruir(l)
	if err != nil {
		return nil, err
	}
	return &Sessao{Pasta: pasta, Livro: l, Estado: e, Cofre: Cofre{Raiz: pasta}}, nil
}

// gravar anexa o evento e reconstrói o estado (que pode trazer eventos de outros processos).
func (s *Sessao) gravar(tipo string, v any) error {
	if _, err := s.Livro.Anexar(tipo, v); err != nil {
		return err
	}
	e, err := Reconstruir(s.Livro)
	if err != nil {
		return err
	}
	s.Estado = e
	return nil
}

// Resultado de uma inclusão: Criado=false quando o item já existia (operação idempotente).
type Resultado struct {
	ID     string `json:"id"`
	Criado bool   `json:"criado"`
}

func (s *Sessao) incluir(prefixo, imp, tipo string, v any) (Resultado, error) {
	if id := s.Estado.porImpressao(prefixo, imp); id != "" {
		return Resultado{id, false}, nil
	}
	if err := s.gravar(tipo, v); err != nil {
		return Resultado{}, err
	}
	return Resultado{s.Estado.porImpressao(prefixo, imp), true}, nil
}

func (s *Sessao) AdicionarRequisito(r Requisito) (Resultado, error) {
	if strings.TrimSpace(r.Texto) == "" {
		return Resultado{}, errors.New("requisito sem texto")
	}
	r.ID = ""
	r.Impressao = impressao(norm(r.Texto))
	return s.incluir("REQ", r.Impressao, evRequisito, r)
}

func (s *Sessao) AdicionarRisco(r Risco) (Resultado, error) {
	if strings.TrimSpace(r.Texto) == "" {
		return Resultado{}, errors.New("risco sem texto")
	}
	if r.Impacto < 1 || r.Impacto > 3 || r.Probabilidade < 1 || r.Probabilidade > 3 {
		return Resultado{}, errors.New("impacto e probabilidade vão de 1 (baixo) a 3 (alto)")
	}
	if err := s.conferirIDs(r.RequisitoIDs, nil, nil); err != nil {
		return Resultado{}, err
	}
	r.ID = ""
	r.Impressao = impressao(norm(r.Texto))
	return s.incluir("RSC", r.Impressao, evRisco, r)
}

func (s *Sessao) AdicionarCenario(c Cenario) (Resultado, error) {
	if strings.TrimSpace(c.Titulo) == "" {
		return Resultado{}, errors.New("cenário sem título")
	}
	if err := s.conferirIDs(c.RequisitoIDs, c.RiscoIDs, nil); err != nil {
		return Resultado{}, err
	}
	if c.Chave != "" {
		if ex := s.Estado.CenarioPorChave(c.Chave); ex != nil {
			return Resultado{ex.ID, false}, nil
		}
	}
	c.ID = ""
	base := c.Chave
	if base == "" {
		base = norm(c.Titulo) + "|" + strings.Join(c.RequisitoIDs, ",")
	}
	c.Impressao = impressao(base)
	return s.incluir("CEN", c.Impressao, evCenario, c)
}

func (s *Sessao) conferirIDs(reqs, riscos, cens []string) error {
	for _, id := range reqs {
		if s.Estado.Requisito(id) == nil {
			return fmt.Errorf("requisito %s não existe", id)
		}
	}
	for _, id := range riscos {
		if s.Estado.Risco(id) == nil {
			return fmt.Errorf("risco %s não existe", id)
		}
	}
	for _, id := range cens {
		if s.Estado.Cenario(id) == nil {
			return fmt.Errorf("cenário %s não existe", id)
		}
	}
	return nil
}

// Arquivo de evidência em memória (gerado pelo próprio runner ou importador).
type ArquivoGerado struct {
	Nome  string
	Bytes []byte
}

type NovaExecucao struct {
	CenarioID  string
	Status     Status
	Config     string
	Executor   string
	Referencia string
	DuracaoMs  int64
	Notas      string
	Instavel   bool
	Arquivos   []string        // caminhos no disco
	Gerados    []ArquivoGerado // conteúdo pronto
}

// RegistrarExecucao aplica a política de evidência: passou/falhou só com evidência guardada e
// conferida; bloqueado/pulado só com motivo.
func (s *Sessao) RegistrarExecucao(n NovaExecucao) (Resultado, error) {
	c := s.Estado.Cenario(n.CenarioID)
	if c == nil {
		return Resultado{}, fmt.Errorf("cenário %s não existe", n.CenarioID)
	}
	if !StatusValido(n.Status) {
		return Resultado{}, fmt.Errorf("status inválido %q (passou, falhou, bloqueado, pulado)", n.Status)
	}
	if n.Executor == "" {
		n.Executor = "manual"
	}
	var evs []Evidencia
	for _, a := range n.Arquivos {
		ev, err := s.Cofre.Guardar(a)
		if err != nil {
			return Resultado{}, err
		}
		evs = append(evs, ev)
	}
	for _, g := range n.Gerados {
		ev, err := s.Cofre.GuardarBytes(g.Nome, g.Bytes)
		if err != nil {
			return Resultado{}, err
		}
		evs = append(evs, ev)
	}
	switch n.Status {
	case Passou, Falhou:
		if len(evs) == 0 {
			return Resultado{}, fmt.Errorf("%s exige evidência (--evidencia): sem execução comprovada não há resultado", n.Status)
		}
	case Bloqueado, Pulado:
		if strings.TrimSpace(n.Notas) == "" {
			return Resultado{}, fmt.Errorf("%s exige o motivo (--notas)", n.Status)
		}
	}
	hashes := make([]string, len(evs))
	for i, e := range evs {
		hashes[i] = e.SHA256
	}
	x := Execucao{
		CenarioID: c.ID, Status: n.Status, Config: n.Config, Executor: n.Executor, Referencia: n.Referencia,
		DuracaoMs: n.DuracaoMs, Notas: n.Notas, Instavel: n.Instavel, Evidencias: evs,
		Em: time.Now().UTC().Format(time.RFC3339),
	}
	x.Impressao = impressao(c.ID, string(n.Status), n.Config, n.Executor, n.Referencia, strings.Join(hashes, ","))
	return s.incluir("EXE", x.Impressao, evExecucao, x)
}

func (s *Sessao) RegistrarAchado(a Achado) (Resultado, error) {
	a.ID, a.Aberto = "", true
	if strings.TrimSpace(a.Titulo) == "" {
		return Resultado{}, errors.New("achado sem título")
	}
	if err := s.conferirIDs(a.RequisitoIDs, nil, a.CenarioIDs); err != nil {
		return Resultado{}, err
	}
	var execs []*Execucao
	for _, id := range a.ExecucaoIDs {
		x := s.Estado.Execucao(id)
		if x == nil {
			return Resultado{}, fmt.Errorf("execução %s não existe", id)
		}
		execs = append(execs, x)
		a.CenarioIDs = uniao(a.CenarioIDs, []string{x.CenarioID})
	}
	for _, cid := range a.CenarioIDs {
		if c := s.Estado.Cenario(cid); c != nil {
			a.RequisitoIDs = uniao(a.RequisitoIDs, c.RequisitoIDs)
		}
	}
	switch a.Tipo {
	case Defeito:
		if !contem(Severidades, a.Severidade) {
			return Resultado{}, fmt.Errorf("defeito exige --severidade (%s)", strings.Join(Severidades, ", "))
		}
		if !contem(Prioridades, a.Prioridade) {
			return Resultado{}, fmt.Errorf("defeito exige --prioridade (%s)", strings.Join(Prioridades, ", "))
		}
		if strings.TrimSpace(a.JustSeveridade) == "" || strings.TrimSpace(a.JustPrioridade) == "" {
			return Resultado{}, errors.New("severidade e prioridade são decisões diferentes: justifique cada uma (--just-severidade, --just-prioridade)")
		}
		if strings.TrimSpace(a.Esperado) == "" || strings.TrimSpace(a.Obtido) == "" {
			return Resultado{}, errors.New("defeito exige --esperado e --obtido")
		}
		ok := false
		for _, x := range execs {
			if x.Status == Falhou && len(x.Evidencias) > 0 {
				ok = true
			}
		}
		if !ok {
			return Resultado{}, errors.New("defeito precisa de uma execução 'falhou' com evidência (--execucao); sem reprodução, registre como duvida")
		}
	case RiscoObs, Ambiente:
		ok := false
		for _, x := range execs {
			if len(x.Evidencias) > 0 || x.Status == Bloqueado {
				ok = true
			}
		}
		if !ok {
			return Resultado{}, fmt.Errorf("%s precisa de uma execução que mostre a condição (--execucao)", a.Tipo)
		}
	case Duvida, Melhoria:
	default:
		return Resultado{}, fmt.Errorf("tipo inválido %q (defeito, risco, duvida, melhoria, ambiente)", a.Tipo)
	}
	sort.Strings(a.ExecucaoIDs)
	a.Impressao = impressao(string(a.Tipo), norm(a.Titulo), strings.Join(a.ExecucaoIDs, ","), strings.Join(a.CenarioIDs, ","))
	return s.incluir("ACH", a.Impressao, evAchado, a)
}

func (s *Sessao) FecharAchado(id, motivo string) error {
	a := s.Estado.Achado(id)
	if a == nil {
		return fmt.Errorf("achado %s não existe", id)
	}
	if !a.Aberto {
		return nil
	}
	if strings.TrimSpace(motivo) == "" {
		return errors.New("fechar achado exige o motivo")
	}
	return s.gravar(evFechado, fechamento{ID: a.ID, Motivo: motivo})
}

var naoSlug = regexp.MustCompile(`[^a-z0-9]+`)

func slug(s string) string {
	s = strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "é", "e", "ê", "e", "í", "i", "ó", "o", "ô", "o", "õ", "o", "ú", "u", "ç", "c").Replace(strings.ToLower(s))
	s = strings.Trim(naoSlug.ReplaceAllString(s, "-"), "-")
	if len(s) > 40 {
		s = strings.TrimRight(s[:40], "-")
	}
	if s == "" {
		s = "rodada"
	}
	return s
}
