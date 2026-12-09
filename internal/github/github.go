// Package github é um cliente mínimo da API REST do GitHub (só biblioteca padrão), usado pelo
// painel para listar repositórios, abrir o PR da esteira, aplicar os rulesets e buscar os
// resultados de QA das execuções. O token fica no servidor; o navegador nunca o vê.
package github

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Cliente struct {
	Token string
	Base  string // padrão https://api.github.com
	HTTP  *http.Client
}

func Novo(token string) *Cliente {
	return &Cliente{Token: token, Base: "https://api.github.com", HTTP: &http.Client{Timeout: 60 * time.Second}}
}

type ErroAPI struct {
	Status   int
	Mensagem string
}

func (e *ErroAPI) Error() string { return fmt.Sprintf("GitHub %d: %s", e.Status, e.Mensagem) }

func EhNaoEncontrado(err error) bool {
	var e *ErroAPI
	return errors.As(err, &e) && e.Status == http.StatusNotFound
}

func (c *Cliente) req(metodo, caminho string, corpo, saida any) error {
	var r io.Reader
	if corpo != nil {
		b, err := json.Marshal(corpo)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	u := caminho
	if !strings.HasPrefix(u, "https://") {
		u = c.Base + caminho
	}
	q, err := http.NewRequest(metodo, u, r)
	if err != nil {
		return err
	}
	q.Header.Set("Accept", "application/vnd.github+json")
	q.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	q.Header.Set("Authorization", "Bearer "+c.Token)
	if corpo != nil {
		q.Header.Set("Content-Type", "application/json")
	}
	res, err := c.HTTP.Do(q) // #nosec G704 -- destino fixo: API do GitHub
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 32<<20))
	if res.StatusCode >= 300 {
		var m struct {
			Message string `json:"message"`
			Errors  []any  `json:"errors"`
		}
		_ = json.Unmarshal(b, &m)
		msg := m.Message
		if len(m.Errors) > 0 {
			e, _ := json.Marshal(m.Errors)
			msg += " " + string(e)
		}
		return &ErroAPI{res.StatusCode, msg}
	}
	if saida != nil && len(b) > 0 {
		return json.Unmarshal(b, saida)
	}
	return nil
}

// ---------- repositórios ----------

type Repo struct {
	ID           int64     `json:"id"`
	Nome         string    `json:"name"`
	NomeCompleto string    `json:"full_name"`
	Privado      bool      `json:"private"`
	Descricao    string    `json:"description"`
	Linguagem    string    `json:"language"`
	BranchPadrao string    `json:"default_branch"`
	AtualizadoEm time.Time `json:"pushed_at"`
	URL          string    `json:"html_url"`
	Arquivado    bool      `json:"archived"`
	Dono         struct {
		Login  string `json:"login"`
		Tipo   string `json:"type"`
		Avatar string `json:"avatar_url"`
	} `json:"owner"`
	Permissoes struct {
		Admin bool `json:"admin"`
		Push  bool `json:"push"`
	} `json:"permissions"`
}

func (c *Cliente) Repos() ([]Repo, error) {
	var todos []Repo
	for p := 1; p <= 10; p++ {
		var pg []Repo
		if err := c.req("GET", fmt.Sprintf("/user/repos?per_page=100&sort=pushed&page=%d", p), nil, &pg); err != nil {
			return nil, err
		}
		todos = append(todos, pg...)
		if len(pg) < 100 {
			break
		}
	}
	return todos, nil
}

func (c *Cliente) Repo(nome string) (Repo, error) {
	var r Repo
	return r, c.req("GET", "/repos/"+nome, nil, &r)
}

// Tarball baixa o código de um ref (gzip de tar).
func (c *Cliente) Tarball(nome, ref string) ([]byte, error) {
	q, err := http.NewRequest("GET", c.Base+"/repos/"+nome+"/tarball/"+url.PathEscape(ref), nil)
	if err != nil {
		return nil, err
	}
	q.Header.Set("Authorization", "Bearer "+c.Token)
	res, err := c.HTTP.Do(q) // #nosec G704 -- destino fixo: API do GitHub
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != 200 {
		return nil, &ErroAPI{res.StatusCode, "tarball"}
	}
	return io.ReadAll(io.LimitReader(res.Body, 512<<20))
}

func (c *Cliente) ShaDe(nome, ref string) (string, error) {
	var r struct {
		Sha string `json:"sha"`
	}
	return r.Sha, c.req("GET", "/repos/"+nome+"/commits/"+url.PathEscape(ref), nil, &r)
}

// Arquivo devolve o conteúdo de um arquivo no ref (nil se não existir).
func (c *Cliente) Arquivo(nome, caminho, ref string) ([]byte, error) {
	var r struct {
		Conteudo string `json:"content"`
	}
	err := c.req("GET", "/repos/"+nome+"/contents/"+caminho+"?ref="+url.QueryEscape(ref), nil, &r)
	if EhNaoEncontrado(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(strings.ReplaceAll(r.Conteudo, "\n", ""))
}

// ---------- commit com vários arquivos + PR ----------

type ArquivoNovo struct {
	Caminho  string `json:"caminho"`
	Conteudo string `json:"conteudo"`
}

// CommitarEmBranch cria (ou move) a branch a partir de base e grava todos os arquivos num commit só.
func (c *Cliente) CommitarEmBranch(nome, base, branch, mensagem string, arqs []ArquivoNovo) (string, error) {
	baseSha, err := c.ShaDe(nome, base)
	if err != nil {
		return "", err
	}
	var commitBase struct {
		Tree struct {
			Sha string `json:"sha"`
		} `json:"tree"`
	}
	if err := c.req("GET", "/repos/"+nome+"/git/commits/"+baseSha, nil, &commitBase); err != nil {
		return "", err
	}
	type item struct {
		Path    string `json:"path"`
		Mode    string `json:"mode"`
		Type    string `json:"type"`
		Content string `json:"content"`
	}
	itens := make([]item, 0, len(arqs))
	for _, a := range arqs {
		modo := "100644"
		if strings.HasSuffix(a.Caminho, ".sh") || strings.HasSuffix(a.Caminho, ".py") {
			modo = "100755"
		}
		itens = append(itens, item{a.Caminho, modo, "blob", a.Conteudo})
	}
	var arvore struct {
		Sha string `json:"sha"`
	}
	if err := c.req("POST", "/repos/"+nome+"/git/trees", map[string]any{"base_tree": commitBase.Tree.Sha, "tree": itens}, &arvore); err != nil {
		return "", err
	}
	if arvore.Sha == commitBase.Tree.Sha && base == branch {
		return baseSha, nil // nada muda: sem commit vazio (que só dispararia a esteira de novo)
	}
	var novo struct {
		Sha string `json:"sha"`
	}
	if err := c.req("POST", "/repos/"+nome+"/git/commits", map[string]any{"message": mensagem, "tree": arvore.Sha, "parents": []string{baseSha}}, &novo); err != nil {
		return "", err
	}
	err = c.req("PATCH", "/repos/"+nome+"/git/refs/heads/"+branch, map[string]any{"sha": novo.Sha, "force": true}, nil)
	if EhNaoEncontrado(err) || isUnprocessable(err) {
		err = c.req("POST", "/repos/"+nome+"/git/refs", map[string]any{"ref": "refs/heads/" + branch, "sha": novo.Sha}, nil)
	}
	return novo.Sha, err
}

func isUnprocessable(err error) bool {
	var e *ErroAPI
	return errors.As(err, &e) && e.Status == http.StatusUnprocessableEntity
}

type PR struct {
	Numero int    `json:"number"`
	URL    string `json:"html_url"`
	Estado string `json:"state"`
	Merged bool   `json:"merged"`
	Head   struct {
		Ref string `json:"ref"`
		Sha string `json:"sha"`
	} `json:"head"`
}

// AbrirPR abre o PR, ou devolve o que já estiver aberto para a mesma branch.
func (c *Cliente) AbrirPR(nome, branch, base, titulo, corpo string) (PR, error) {
	var abertos []PR
	dono := strings.Split(nome, "/")[0]
	if err := c.req("GET", "/repos/"+nome+"/pulls?state=open&head="+url.QueryEscape(dono+":"+branch), nil, &abertos); err == nil && len(abertos) > 0 {
		return abertos[0], nil
	}
	var p PR
	return p, c.req("POST", "/repos/"+nome+"/pulls", map[string]any{"title": titulo, "head": branch, "base": base, "body": corpo}, &p)
}

type Check struct {
	Nome      string `json:"name"`
	Status    string `json:"status"`
	Resultado string `json:"conclusion"`
	URL       string `json:"html_url"`
}

func (c *Cliente) Checks(nome, sha string) ([]Check, error) {
	var r struct {
		Checks []Check `json:"check_runs"`
	}
	return r.Checks, c.req("GET", "/repos/"+nome+"/commits/"+sha+"/check-runs?per_page=100", nil, &r)
}

func (c *Cliente) PRsDaBranch(nome, branch string) ([]PR, error) {
	var ps []PR
	dono := strings.Split(nome, "/")[0]
	return ps, c.req("GET", "/repos/"+nome+"/pulls?state=all&head="+url.QueryEscape(dono+":"+branch), nil, &ps)
}

// Merge faz o merge do PR, só se o head ainda for o sha conferido (ninguém empurrou nada no meio).
func (c *Cliente) Merge(nome string, numero int, sha, titulo string) error {
	return c.req("PUT", fmt.Sprintf("/repos/%s/pulls/%d/merge", nome, numero),
		map[string]any{"sha": sha, "merge_method": "merge", "commit_title": titulo}, nil)
}

func (c *Cliente) PRDetalhe(nome string, numero int) (PR, error) {
	var p PR
	return p, c.req("GET", fmt.Sprintf("/repos/%s/pulls/%d", nome, numero), nil, &p)
}

// ---------- branches e rulesets ----------

func (c *Cliente) CriarBranchSeFaltar(nome, branch, deRef string) (bool, error) {
	if _, err := c.ShaDe(nome, "refs/heads/"+branch); err == nil {
		return false, nil
	}
	sha, err := c.ShaDe(nome, deRef)
	if err != nil {
		return false, err
	}
	return true, c.req("POST", "/repos/"+nome+"/git/refs", map[string]any{"ref": "refs/heads/" + branch, "sha": sha}, nil)
}

type Ruleset struct {
	ID       int    `json:"id"`
	Nome     string `json:"name"`
	Aplicada string `json:"enforcement"`
}

func (c *Cliente) Rulesets(nome string) ([]Ruleset, error) {
	var rs []Ruleset
	return rs, c.req("GET", "/repos/"+nome+"/rulesets?per_page=100", nil, &rs)
}

func (c *Cliente) GravarRuleset(nome string, id int, corpo map[string]any) error {
	if id > 0 {
		return c.req("PUT", fmt.Sprintf("/repos/%s/rulesets/%d", nome, id), corpo, nil)
	}
	return c.req("POST", "/repos/"+nome+"/rulesets", corpo, nil)
}

func (c *Cliente) Time(org, slug string) (int, error) {
	var t struct {
		ID int `json:"id"`
	}
	return t.ID, c.req("GET", "/orgs/"+org+"/teams/"+slug, nil, &t)
}

// ---------- artefatos das execuções ----------

type Artefato struct {
	ID       int64     `json:"id"`
	Nome     string    `json:"name"`
	Expirado bool      `json:"expired"`
	CriadoEm time.Time `json:"created_at"`
	Bytes    int64     `json:"size_in_bytes"`
	Execucao struct {
		ID         int64  `json:"id"`
		HeadBranch string `json:"head_branch"`
		HeadSha    string `json:"head_sha"`
	} `json:"workflow_run"`
}

func (c *Cliente) Artefatos(nome, filtro string) ([]Artefato, error) {
	var r struct {
		Artefatos []Artefato `json:"artifacts"`
	}
	return r.Artefatos, c.req("GET", "/repos/"+nome+"/actions/artifacts?per_page=100&name="+url.QueryEscape(filtro), nil, &r)
}

// BaixarArtefato devolve o zip. O GitHub redireciona para outro host; o cliente HTTP do Go
// não reenvia o Authorization para host diferente.
func (c *Cliente) BaixarArtefato(nome string, id int64) ([]byte, error) {
	q, err := http.NewRequest("GET", fmt.Sprintf("%s/repos/%s/actions/artifacts/%d/zip", c.Base, nome, id), nil)
	if err != nil {
		return nil, err
	}
	q.Header.Set("Authorization", "Bearer "+c.Token)
	res, err := c.HTTP.Do(q) // #nosec G704 -- destino fixo: API do GitHub
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != 200 {
		return nil, &ErroAPI{res.StatusCode, "artefato"}
	}
	return io.ReadAll(io.LimitReader(res.Body, 1<<30))
}

// ---------- execuções de workflow ----------

type Execucao struct {
	ID           int64     `json:"id"`
	Nome         string    `json:"name"`
	Branch       string    `json:"head_branch"`
	Sha          string    `json:"head_sha"`
	Evento       string    `json:"event"`
	Status       string    `json:"status"`
	Conclusao    string    `json:"conclusion"`
	CriadaEm     time.Time `json:"created_at"`
	IniciadaEm   time.Time `json:"run_started_at"`
	AtualizadaEm time.Time `json:"updated_at"`
	URL          string    `json:"html_url"`
	Titulo       string    `json:"display_title"`
	Caminho      string    `json:"path"`
	PRs          []struct {
		Numero int `json:"number"`
	} `json:"pull_requests"`
}

func (c *Cliente) Execucoes(nome string, n int) ([]Execucao, error) {
	var r struct {
		Execucoes []Execucao `json:"workflow_runs"`
	}
	return r.Execucoes, c.req("GET", fmt.Sprintf("/repos/%s/actions/runs?per_page=%d&exclude_pull_requests=false", nome, n), nil, &r)
}

type Usuario struct {
	Login  string `json:"login"`
	Nome   string `json:"name"`
	Avatar string `json:"avatar_url"`
}

func (c *Cliente) Eu() (Usuario, error) {
	var u Usuario
	return u, c.req("GET", "/user", nil, &u)
}

// Get: leitura genérica da API (caminho começando em /).
func (c *Cliente) Get(caminho string, saida any) error { return c.req("GET", caminho, nil, saida) }
