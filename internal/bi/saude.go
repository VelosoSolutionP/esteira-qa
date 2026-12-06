package bi

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/VelosoSolutionP/esteira-qa/internal/diagnostico"
	"github.com/VelosoSolutionP/esteira-qa/internal/github"
)

// Saude é a foto de uma esteira inteira, não só do portão de QA: cada etapa da última execução,
// as vulnerabilidades que a segurança achou, o deploy e um índice de risco com o motivo de cada ponto perdido.
type Saude struct {
	Repo       string       `json:"repo"`
	Workflow   bool         `json:"workflow"` // tem a esteira (job esteira-ok)
	Rodando    bool         `json:"rodando"`
	Branch     string       `json:"branch"`
	Em         time.Time    `json:"em"`
	URL        string       `json:"url"`
	DuracaoS   float64      `json:"duracaoS"`
	Verde      bool         `json:"verde"`
	Etapas     []Etapa      `json:"etapas"`
	Seguranca  Seguranca    `json:"seguranca"`
	Deploy     *DeployInfo  `json:"deploy,omitempty"`
	Execucoes  int          `json:"execucoes"` // da esteira, nos últimos 30 dias
	TaxaVerde  *float64     `json:"taxaVerde"` // % dessas execuções verdes
	Indice     int          `json:"indice"`    // 0–100, maior = mais saudável
	Risco      string       `json:"risco"`     // baixo | moderado | alto | critico
	Penalidade []Penalidade `json:"penalidades"`
	QA         *QAResumo    `json:"qa,omitempty"`
}

// Categorias de etapa, na ordem da esteira.
var Categorias = []string{"build", "testes", "seguranca", "imagem", "promocao", "qa", "final"}

type Etapa struct {
	Nome      string `json:"nome"`
	Categoria string `json:"categoria"`
	Resultado string `json:"resultado"` // success | failure | skipped | cancelled | "" (rodando)
	URL       string `json:"url"`
}

type Seguranca struct {
	Criticas  int         `json:"criticas"`
	Altas     int         `json:"altas"`
	Fontes    []FonteVuln `json:"fontes"`
	Verificas int         `json:"verificacoes"` // etapas de segurança na esteira
	Verdes    int         `json:"verdes"`
	PctVerde  *float64    `json:"pctVerde"`
}

type FonteVuln struct {
	Onde     string `json:"onde"`   // job
	Tipo     string `json:"tipo"`   // trivy | npm | gosec | govulncheck
	Origem   string `json:"origem"` // sistema | base | app | código | dependências
	Criticas int    `json:"criticas"`
	Altas    int    `json:"altas"`
	URL      string `json:"url"`
}

type DeployInfo struct {
	Estado    string `json:"estado"`
	Descricao string `json:"descricao"`
	Ambiente  string `json:"ambiente"`
	URL       string `json:"url"`
	Bloqueado bool   `json:"bloqueado"`
	Falhos    int    `json:"falhos"`
	Vistos    int    `json:"vistos"`
}

type QAResumo struct {
	Aprovado   bool     `json:"aprovado"`
	Cenarios   int      `json:"cenarios"`
	Aprovacao  *float64 `json:"aprovacao"`
	Cobertura  *float64 `json:"cobertura"`
	Defeitos   int      `json:"defeitos"`
	Instaveis  int      `json:"instaveis"`
	SemTriagem int      `json:"semTriagem"`
	Barreiras  []string `json:"barreiras"`
	Avisos     []string `json:"avisos"`
}

type Penalidade struct {
	Area   string `json:"area"` // seguranca | esteira | qa | entrega
	Motivo string `json:"motivo"`
	Pontos int    `json:"pontos"`
}

func categoria(job string) string {
	switch {
	case job == "esteira-ok":
		return "final"
	case strings.HasPrefix(job, "Portão"):
		return "qa"
	case strings.HasPrefix(job, "Promoção"):
		return "promocao"
	case strings.HasPrefix(job, "Testes ("):
		return "testes"
	case strings.HasPrefix(job, "Imagem "):
		return "imagem"
	case strings.HasPrefix(job, "Segurança"):
		return "seguranca"
	}
	return "build"
}

const caminhoEsteira = ".github/workflows/ci.yml"

// saude monta a foto da esteira do repositório a partir das execuções já lidas.
func (c *Coletor) saude(repo string, exs []github.Execucao, ultima *Rodada) Saude {
	s := Saude{Repo: repo, Etapas: []Etapa{}, Seguranca: Seguranca{Fontes: []FonteVuln{}}, Penalidade: []Penalidade{}}
	desde := time.Now().AddDate(0, 0, -30)
	verdes, total := 0, 0
	for _, e := range exs {
		if e.Caminho != caminhoEsteira || e.Status != "completed" || e.CriadaEm.Before(desde) {
			continue
		}
		if e.Conclusao == "cancelled" || e.Conclusao == "skipped" {
			continue
		}
		total++
		if e.Conclusao == "success" {
			verdes++
		}
	}
	s.Execucoes = total
	if total > 0 {
		v := 100 * float64(verdes) / float64(total)
		s.TaxaVerde = &v
	}

	// a execução mais recente da esteira que tem o job final (as do CI antigo não contam)
	tentou := 0
	for _, e := range exs {
		if e.Caminho != caminhoEsteira || tentou >= 4 {
			continue
		}
		if e.Status == "completed" && (e.Conclusao == "cancelled" || e.Conclusao == "skipped") {
			continue
		}
		tentou++
		jobs, err := c.GH.Jobs(repo, e.ID)
		if err != nil || !temJob(jobs, "esteira-ok") {
			continue
		}
		s.Workflow = true
		s.Rodando = e.Status != "completed"
		s.Branch, s.Em, s.URL = e.Branch, e.CriadaEm, e.URL
		if !s.Rodando && !e.IniciadaEm.IsZero() {
			s.DuracaoS = e.AtualizadaEm.Sub(e.IniciadaEm).Seconds()
		}
		s.Verde = e.Status == "completed" && e.Conclusao == "success"
		for _, j := range jobs {
			cat := categoria(j.Nome)
			s.Etapas = append(s.Etapas, Etapa{Nome: j.Nome, Categoria: cat, Resultado: j.Resultado, URL: j.URL})
			if cat == "seguranca" || cat == "imagem" || (cat == "build" && j.Resultado != "skipped") {
				if cat != "build" {
					s.Seguranca.Verificas++
					if j.Resultado == "success" {
						s.Seguranca.Verdes++
					}
				}
				if j.Resultado == "failure" {
					s.Seguranca.Fontes = append(s.Seguranca.Fontes, c.vulnsDoJob(repo, j)...)
				}
			}
		}
		break
	}
	sort.SliceStable(s.Etapas, func(i, j int) bool { return ordemCat(s.Etapas[i].Categoria) < ordemCat(s.Etapas[j].Categoria) })
	if s.Seguranca.Verificas > 0 {
		p := 100 * float64(s.Seguranca.Verdes) / float64(s.Seguranca.Verificas)
		s.Seguranca.PctVerde = &p
	}
	// trivy é a contagem oficial (código + imagens); npm audit e Go entram quando o trivy não cobre
	trivy := false
	for _, f := range s.Seguranca.Fontes {
		if f.Tipo == "trivy" {
			trivy = true
		}
	}
	for _, f := range s.Seguranca.Fontes {
		if f.Tipo == "trivy" || f.Tipo == "gosec" || f.Tipo == "govulncheck" || (f.Tipo == "npm" && !trivy) {
			s.Seguranca.Criticas += f.Criticas
			s.Seguranca.Altas += f.Altas
		}
	}

	s.Deploy = c.deploy(repo)
	if ultima != nil {
		q := &QAResumo{Aprovado: ultima.Aprovado, Cenarios: ultima.Cenarios, Aprovacao: ultima.TaxaAprovacao, Cobertura: ultima.Cobertura,
			Instaveis: len(ultima.Instaveis), SemTriagem: len(ultima.FalhasSemTriagem), Barreiras: []string{}, Avisos: []string{}}
		for _, n := range ultima.DefeitosAbertos {
			q.Defeitos += n
		}
		for _, b := range ultima.Barreiras {
			q.Barreiras = append(q.Barreiras, b.Codigo)
		}
		for _, a := range ultima.Avisos {
			q.Avisos = append(q.Avisos, a.Codigo)
		}
		s.QA = q
	}
	pontuar(&s, ultima)
	return s
}

func ordemCat(c string) int {
	for i, x := range Categorias {
		if x == c {
			return i
		}
	}
	return len(Categorias)
}

func temJob(js []github.Job, nome string) bool {
	for _, j := range js {
		if j.Nome == nome {
			return true
		}
	}
	return false
}

// pontuar calcula o índice (100 = nada a apontar) e guarda o motivo de cada desconto.
func pontuar(s *Saude, u *Rodada) {
	tirar := func(area string, pontos int, motivo string) {
		if pontos > 0 {
			s.Penalidade = append(s.Penalidade, Penalidade{area, motivo, pontos})
		}
	}
	sg := s.Seguranca
	if sg.Criticas > 0 {
		tirar("seguranca", min(30, 15+5*sg.Criticas), fmt.Sprintf("%d vulnerabilidade(s) crítica(s) corrigível(is)", sg.Criticas))
	}
	if sg.Altas > 0 {
		tirar("seguranca", min(20, 5+sg.Altas/2), fmt.Sprintf("%d vulnerabilidade(s) alta(s) corrigível(is)", sg.Altas))
	}
	falhas := map[string]int{}
	for _, e := range s.Etapas {
		if e.Resultado == "failure" && e.Categoria != "final" {
			falhas[e.Categoria]++
		}
	}
	for _, cat := range []string{"build", "testes", "promocao"} {
		if n := falhas[cat]; n > 0 {
			tirar("esteira", min(15, 8*n), fmt.Sprintf("%d etapa(s) de %s falhando", n, nomeCat(cat)))
		}
	}
	if !s.Workflow {
		tirar("esteira", 20, "sem esteira com portão (só o CI antigo ou nenhum)")
	}
	if s.TaxaVerde != nil && *s.TaxaVerde < 80 {
		tirar("esteira", min(10, int((80-*s.TaxaVerde)/8)+1), fmt.Sprintf("só %.0f%% das execuções verdes em 30 dias", *s.TaxaVerde))
	}
	switch {
	case u == nil:
		tirar("qa", 15, "nenhuma rodada do portão de QA (sem evidência de teste)")
	case !u.Aprovado:
		tirar("qa", 20, "portão de QA barrou a última rodada")
	}
	if u != nil {
		if u.TaxaAprovacao != nil && *u.TaxaAprovacao < 100 {
			tirar("qa", min(10, int((100-*u.TaxaAprovacao)/3)+1), fmt.Sprintf("%.1f%% dos cenários passaram", *u.TaxaAprovacao))
		}
		crit := u.DefeitosAbertos["critica"] + u.DefeitosAbertos["alta"]
		tirar("qa", min(15, 5*crit), fmt.Sprintf("%d defeito(s) crítico(s)/alto(s) aberto(s)", crit))
		tirar("qa", min(6, 2*len(u.Instaveis)), fmt.Sprintf("%d teste(s) instável(is)", len(u.Instaveis)))
		if u.Cenarios == 0 {
			tirar("qa", 10, "o portão não achou nenhum teste")
		}
	}
	if d := s.Deploy; d != nil && (d.Estado == "failure" || d.Estado == "error") {
		m := "último deploy falhou"
		if d.Bloqueado {
			m = "deploy bloqueado pela plataforma (" + d.Ambiente + ")"
		}
		tirar("entrega", 10, m)
	}
	s.Indice = 100
	for _, p := range s.Penalidade {
		s.Indice -= p.Pontos
	}
	s.Indice = max(0, s.Indice)
	switch {
	case s.Indice >= 85:
		s.Risco = "baixo"
	case s.Indice >= 70:
		s.Risco = "moderado"
	case s.Indice >= 50:
		s.Risco = "alto"
	default:
		s.Risco = "critico"
	}
	sort.SliceStable(s.Penalidade, func(i, j int) bool { return s.Penalidade[i].Pontos > s.Penalidade[j].Pontos })
}

func nomeCat(c string) string {
	return map[string]string{"build": "build", "testes": "testes", "promocao": "promoção", "seguranca": "segurança", "imagem": "imagem", "qa": "QA", "final": "esteira-ok"}[c]
}

var (
	reTotalTrivy = regexp.MustCompile(`Total: \d+ \(HIGH: (\d+), CRITICAL: (\d+)\)`)
	reNpmSev     = regexp.MustCompile(`(\d+) (critical|high)(?: severity)?`)
	reNpmLinha   = regexp.MustCompile(`vulnerabilit(y|ies)`)
	reGosec      = regexp.MustCompile(`Issues\s*:\s*(\d+)`)
	reGovuln     = regexp.MustCompile(`affected by (\d+) vulnerabilit`)
)

// vulnsDoJob lê (uma vez; o log de um job concluído não muda) o que o job achou.
func (c *Coletor) vulnsDoJob(repo string, j github.Job) []FonteVuln {
	arq := filepath.Join(c.Pasta, "jobs", strings.ReplaceAll(repo, "/", "__")+"-"+strconv.FormatInt(j.ID, 10)+".json")
	var fs []FonteVuln
	if b, err := os.ReadFile(arq); err == nil { // #nosec G304 -- nome montado aqui
		if json.Unmarshal(b, &fs) == nil {
			return fs
		}
	}
	log, err := c.GH.LogJob(repo, j.ID)
	if err != nil {
		return nil
	}
	fs = LerVulns(j.Nome, j.URL, log)
	if err := os.MkdirAll(filepath.Dir(arq), 0o750); err == nil {
		if b, err := json.Marshal(fs); err == nil {
			_ = os.WriteFile(arq, b, 0o600)
		}
	}
	return fs
}

// LerVulns extrai do log de um job as contagens de vulnerabilidade alta e crítica por ferramenta.
func LerVulns(job, url, log string) []FonteVuln {
	fs := []FonteVuln{}
	var tc, th int
	for _, m := range reTotalTrivy.FindAllStringSubmatch(log, -1) {
		h, _ := strconv.Atoi(m[1])
		c, _ := strconv.Atoi(m[2])
		th, tc = th+h, tc+c
	}
	if th+tc > 0 {
		origem := "dependências"
		if strings.HasPrefix(job, "Imagem ") {
			a := diagnostico.AnalisarImagem(log)
			var partes []string
			if a.OS > 0 {
				partes = append(partes, "sistema")
			}
			if a.Base > 0 {
				partes = append(partes, "npm da imagem base")
			}
			if a.App > 0 {
				partes = append(partes, "app")
			}
			origem = "imagem: " + strings.Join(partes, ", ")
		}
		fs = append(fs, FonteVuln{Onde: job, Tipo: "trivy", Origem: origem, Criticas: tc, Altas: th, URL: url})
	}
	if strings.HasPrefix(job, "Node ") {
		var nc, nh int
		for _, l := range diagnostico.Linhas(log) {
			if !reNpmLinha.MatchString(l) {
				continue
			}
			for _, m := range reNpmSev.FindAllStringSubmatch(l, -1) {
				n, _ := strconv.Atoi(m[1])
				if m[2] == "critical" {
					nc = max(nc, n)
				} else {
					nh = max(nh, n)
				}
			}
		}
		if nc+nh > 0 {
			fs = append(fs, FonteVuln{Onde: job, Tipo: "npm", Origem: "dependências npm", Criticas: nc, Altas: nh, URL: url})
		}
	}
	if m := reGosec.FindStringSubmatch(log); m != nil {
		if n, _ := strconv.Atoi(m[1]); n > 0 {
			fs = append(fs, FonteVuln{Onde: job, Tipo: "gosec", Origem: "código", Altas: n, URL: url})
		}
	}
	if m := reGovuln.FindStringSubmatch(log); m != nil {
		if n, _ := strconv.Atoi(m[1]); n > 0 {
			fs = append(fs, FonteVuln{Onde: job, Tipo: "govulncheck", Origem: "dependências Go", Altas: n, URL: url})
		}
	}
	return fs
}

// deploy: o último deploy publicado no GitHub (Vercel, Netlify...) e quantos dos recentes falharam.
func (c *Coletor) deploy(repo string) *DeployInfo {
	deps, err := c.GH.Deploys(repo, 5)
	if err != nil || len(deps) == 0 {
		return nil
	}
	d := &DeployInfo{Vistos: len(deps), Ambiente: deps[0].Ambiente}
	for i, dep := range deps {
		st, err := c.GH.UltimoStatus(repo, dep.ID)
		if err != nil {
			continue
		}
		if st.Estado == "failure" || st.Estado == "error" {
			d.Falhos++
		}
		if i == 0 {
			d.Estado, d.Descricao, d.URL = st.Estado, st.Descricao, st.URL
			d.Bloqueado = strings.Contains(strings.ToLower(st.Descricao), "blocked")
		}
	}
	return d
}
