package painel

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/VelosoSolutionP/esteira-qa/internal/bi"
	"github.com/VelosoSolutionP/esteira-qa/internal/fabrica"
	"github.com/VelosoSolutionP/esteira-qa/internal/github"
)

// Fabrica liga o painel ao GitHub: criar esteira num repositório, proteger as branches e o BI.
// Só existe quando o servidor tem token do GitHub; todas as rotas exigem o EQA_TOKEN.
type Fabrica struct {
	GH        *github.Cliente
	Zest      string
	Pasta     string // estado do painel: esteiras.json e cache do BI
	Ambientes []string
	EqaRepo   string
	PeRepo    string
	PeRef     string
	Coletor   *bi.Coletor
	Vercel    string // token da Vercel (opcional): habilita publicar pela conta dona do projeto

	mu sync.Mutex
}

var nomeRepo = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,100}/[A-Za-z0-9_.-]{1,100}$`)

const branchEsteira = "esteira-qa/criar-esteira"

func (f *Fabrica) rotas(m *http.ServeMux, s Servidor) {
	m.HandleFunc("GET /api/eu", s.exigirToken(f.eu))
	m.HandleFunc("GET /api/github/repos", s.exigirToken(f.repos))
	m.HandleFunc("GET /api/bi", s.exigirToken(f.bi))
	m.HandleFunc("POST /api/esteira/previa", s.exigirToken(f.previa))
	m.HandleFunc("POST /api/esteira/criar", s.exigirToken(f.criar))
	m.HandleFunc("POST /api/esteira/proteger", s.exigirToken(f.proteger))
	m.HandleFunc("GET /api/esteira/pr", s.exigirToken(f.pr))
	m.HandleFunc("GET /api/diagnostico", s.exigirToken(f.diagnostico))
	m.HandleFunc("POST /api/diagnostico/corrigir", s.exigirToken(f.corrigir))
	m.HandleFunc("POST /api/diagnostico/corrigir-tudo", s.exigirToken(f.corrigirTudo))
	m.HandleFunc("POST /api/vercel/conectar", s.exigirToken(f.conectarVercel))
}

// exigirToken: rotas que agem no GitHub nunca ficam abertas, mesmo sem EQA_TOKEN configurado.
func (s Servidor) exigirToken(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.Token == "" || !s.tokenOk(r) {
			http.Error(w, "não autorizado", http.StatusUnauthorized)
			return
		}
		h(w, r)
	}
}

func falhar(w http.ResponseWriter, err error) {
	st := http.StatusBadGateway
	var e *github.ErroAPI
	if errors.As(err, &e) && e.Status < 500 {
		st = e.Status
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(st)
	_ = json.NewEncoder(w).Encode(map[string]string{"erro": err.Error()})
}

func (f *Fabrica) eu(w http.ResponseWriter, _ *http.Request) {
	u, err := f.GH.Eu()
	if err != nil {
		falhar(w, err)
		return
	}
	responder(w, u)
}

func (f *Fabrica) repos(w http.ResponseWriter, _ *http.Request) {
	rs, err := f.GH.Repos()
	if err != nil {
		falhar(w, err)
		return
	}
	criadas := f.esteiras()
	type item struct {
		Nome       string `json:"nome"`
		Descricao  string `json:"descricao"`
		Linguagem  string `json:"linguagem"`
		Privado    bool   `json:"privado"`
		Admin      bool   `json:"admin"`
		Escrita    bool   `json:"escrita"`
		Atualizado string `json:"atualizado"`
		URL        string `json:"url"`
		Padrao     string `json:"padrao"`
		Esteira    bool   `json:"esteira"`
		Travavel   bool   `json:"travavel"` // dica rápida (público); a prévia confere no GitHub
		Avatar     string `json:"avatar"`
	}
	out := []item{}
	for _, r := range rs {
		if r.Arquivado || !r.Permissoes.Push {
			continue
		}
		out = append(out, item{r.NomeCompleto, r.Descricao, r.Linguagem, r.Privado, r.Permissoes.Admin, r.Permissoes.Push,
			r.AtualizadoEm.Format("2006-01-02T15:04:05Z"), r.URL, r.BranchPadrao, criadas[r.NomeCompleto], !r.Privado, r.Dono.Avatar})
	}
	responder(w, out)
}

func (f *Fabrica) bi(w http.ResponseWriter, r *http.Request) {
	p, err := f.Coletor.Painel(r.URL.Query().Get("forcar") == "1")
	if err != nil {
		falhar(w, err)
		return
	}
	responder(w, p)
}

type pedidoEsteira struct {
	Repo     string   `json:"repo"`
	Sistemas []string `json:"sistemas"`
}

func lerRepo(w http.ResponseWriter, r *http.Request) (pedidoEsteira, bool) {
	var c pedidoEsteira
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&c); err != nil || !nomeRepo.MatchString(c.Repo) {
		http.Error(w, "repo inválido (use dono/nome)", http.StatusBadRequest)
		return c, false
	}
	vistos := map[string]bool{}
	var sis []string
	for _, so := range c.Sistemas {
		if (so == "linux" || so == "windows" || so == "macos") && !vistos[so] {
			vistos[so] = true
			sis = append(sis, so)
		}
	}
	if len(sis) == 0 {
		sis = []string{"linux", "windows"}
	}
	c.Sistemas = sis
	return c, true
}

func (f *Fabrica) montar(r *http.Request, ped pedidoEsteira) (*fabrica.Esteira, github.Repo, error) {
	repo := ped.Repo
	info, err := f.GH.Repo(repo)
	if err != nil {
		return nil, info, err
	}
	tgz, err := f.GH.Tarball(repo, info.BranchPadrao)
	if err != nil {
		return nil, info, err
	}
	eqa, err := f.GH.ShaDe(f.EqaRepo, "main")
	if err != nil {
		return nil, info, err
	}
	pe, err := f.GH.ShaDe(f.PeRepo, f.PeRef)
	if err != nil {
		return nil, info, err
	}
	e, err := fabrica.Montar(r.Context(), fabrica.Pedido{Repo: repo, Tarball: tgz, Zest: f.Zest, EqaCommit: eqa,
		PeCommit: pe, PeRepo: f.PeRepo, Ambientes: f.ambientesDe(info), Sistemas: ped.Sistemas, PastaTemp: os.TempDir()})
	return e, info, err
}

// ambientesDe: o ambiente mais alto é a branch padrão do repositório (main, master...).
func (f *Fabrica) ambientesDe(info github.Repo) []string {
	amb := append([]string{}, f.Ambientes...)
	if n := len(amb); n > 0 && info.BranchPadrao != "" {
		amb[n-1] = info.BranchPadrao
	}
	return amb
}

// destinoPR: o ambiente mais baixo que já existe (a esteira entra como qualquer outra mudança).
func (f *Fabrica) destinoPR(repo string, info github.Repo) string {
	for _, a := range f.ambientesDe(info) {
		if _, err := f.GH.ShaDe(repo, "refs/heads/"+a); err == nil {
			return a
		}
	}
	return info.BranchPadrao
}

func (f *Fabrica) previa(w http.ResponseWriter, r *http.Request) {
	ped, ok := lerRepo(w, r)
	if !ok {
		return
	}
	e, _, err := f.montar(r, ped)
	if err != nil {
		falhar(w, err)
		return
	}
	e.Travavel = fabrica.PodeTravar(f.GH, ped.Repo)
	responder(w, e)
}

func (f *Fabrica) criar(w http.ResponseWriter, r *http.Request) {
	ped, ok := lerRepo(w, r)
	if !ok {
		return
	}
	pr, e, err := f.abrirEsteira(r, ped)
	if err != nil {
		falhar(w, err)
		return
	}
	responder(w, map[string]any{"pr": pr, "esteira": e})
}

// abrirEsteira monta a esteira e abre (ou atualiza) o PR dela no repositório.
func (f *Fabrica) abrirEsteira(r *http.Request, ped pedidoEsteira) (github.PR, *fabrica.Esteira, error) {
	repo := ped.Repo
	e, info, err := f.montar(r, ped)
	if err != nil {
		return github.PR{}, nil, err
	}
	arqs := []github.ArquivoNovo{{Caminho: ".github/workflows/ci.yml", Conteudo: e.CI}}
	if !e.TemQaIni {
		arqs = append(arqs, github.ArquivoNovo{Caminho: "qa.ini", Conteudo: e.QaIni})
	}
	msg := "Esteira: ZEST Pipeline + promoção (pe) + portão de QA (eqa)\n\nMontada pela fábrica da Esteira QA."
	destino := f.destinoPR(repo, info)
	// PR da esteira já aberto: a versão nova entra por cima, preservando as correções já feitas nele
	partida := destino
	if pr, _ := f.prEsteiraAberto(repo); pr != nil {
		partida = branchEsteira
	}
	if _, err := f.GH.CommitarEmBranch(repo, partida, branchEsteira, msg, arqs); err != nil {
		return github.PR{}, nil, err
	}
	var testes strings.Builder
	for _, x := range e.Receitas {
		testes.WriteString("- " + x.Nome + "\n")
	}
	if testes.Len() == 0 {
		testes.WriteString("- nenhum teste automatizado encontrado: o portão aprova com aviso até existir teste\n")
	}
	base := "base do ZEST Pipeline: build, segurança, imagens"
	if len(e.JobsZest) == 0 {
		base = "(o ZEST não gerou base para esta stack)"
	}
	corpo := "Esteira montada pela **Esteira QA**:\n\n" +
		"| Job | O que faz |\n|---|---|\n" +
		"| " + strings.Join(append(e.JobsZest, "—")[:max(1, len(e.JobsZest))], ", ") + " | " + base + " |\n" +
		"| `testes` | a suíte de cada stack em " + strings.Join(e.Sistemas, " e ") + " |\n" +
		"| `promocao` | `pe esteira conferir`: nada pula " + strings.Join(f.ambientesDe(info), " → ") + " |\n" +
		"| `portao-qa` | `eqa`: junta os resultados de todos os sistemas; falha em um só já barra |\n" +
		"| `esteira-ok` | único check exigido nas branches protegidas |\n\n" +
		"**Testes detectados**\n\n" + testes.String() + "\n" +
		"Depois do merge, ative a proteção no painel (Nova esteira → Ativar proteção): " + strings.Join(f.ambientesDe(info), ", ") +
		" passam a exigir PR com `esteira-ok` verde.\n\n🤖 Generated with [Claude Code](https://claude.com/claude-code)"
	pr, err := f.GH.AbrirPR(repo, branchEsteira, destino, "Esteira com portão de QA", corpo)
	if err != nil {
		return pr, nil, err
	}
	f.registrar(repo)
	return pr, e, nil
}

func (f *Fabrica) proteger(w http.ResponseWriter, r *http.Request) {
	ped, ok := lerRepo(w, r)
	if !ok {
		return
	}
	repo := ped.Repo
	info, err := f.GH.Repo(repo)
	if err != nil {
		falhar(w, err)
		return
	}
	passos, err := fabrica.Proteger(f.GH, repo, f.ambientesDe(info))
	if errors.Is(err, fabrica.ErrPlano) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusPaymentRequired)
		_ = json.NewEncoder(w).Encode(map[string]any{"erro": err.Error(), "plano": true, "passos": passos})
		return
	}
	if err != nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusBadGateway)
		_ = json.NewEncoder(w).Encode(map[string]any{"erro": err.Error(), "passos": passos})
		return
	}
	f.registrar(repo)
	responder(w, map[string]any{"passos": passos})
}

// pr: estado do PR da esteira (ou de um número) e os checks do último commit.
func (f *Fabrica) pr(w http.ResponseWriter, r *http.Request) {
	repo := r.URL.Query().Get("repo")
	if !nomeRepo.MatchString(repo) {
		http.Error(w, "repo inválido", http.StatusBadRequest)
		return
	}
	var p github.PR
	if n, err := strconv.Atoi(r.URL.Query().Get("numero")); err == nil && n > 0 {
		if p, err = f.GH.PRDetalhe(repo, n); err != nil {
			falhar(w, err)
			return
		}
	} else {
		ps, err := f.GH.PRsDaBranch(repo, branchEsteira)
		if err != nil {
			falhar(w, err)
			return
		}
		if len(ps) == 0 {
			responder(w, map[string]any{"pr": nil})
			return
		}
		if p, err = f.GH.PRDetalhe(repo, ps[0].Numero); err != nil {
			falhar(w, err)
			return
		}
	}
	cs, err := f.GH.Checks(repo, p.Head.Sha)
	if err != nil {
		falhar(w, err)
		return
	}
	if cs == nil {
		cs = []github.Check{}
	}
	sort.Slice(cs, func(i, j int) bool { return cs[i].Nome < cs[j].Nome })
	responder(w, map[string]any{"pr": p, "checks": cs})
}

func (f *Fabrica) arqEsteiras() string { return filepath.Join(f.Pasta, "esteiras.json") }

func (f *Fabrica) esteiras() map[string]bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	m := map[string]bool{}
	if b, err := os.ReadFile(f.arqEsteiras()); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func (f *Fabrica) Registradas() []string {
	var out []string
	for k := range f.esteiras() {
		out = append(out, k)
	}
	return out
}

func (f *Fabrica) registrar(repo string) {
	m := f.esteiras()
	m[repo] = true
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := os.MkdirAll(f.Pasta, 0o750); err != nil {
		return
	}
	b, _ := json.Marshal(m)
	_ = os.WriteFile(f.arqEsteiras(), b, 0o600)
}
