// Package gitlab é o cliente da API REST v4 do GitLab (gitlab.com ou instância própria) que a
// fábrica usa: ler o projeto, baixar o código, commitar a esteira, abrir o MR e travar o merge.
package gitlab

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Cliente struct {
	Base  string // https://gitlab.com/api/v4
	Token string // token pessoal ou de projeto com escopo api
	HTTP  *http.Client
}

func Novo(base, token string) *Cliente {
	if base == "" {
		base = "https://gitlab.com"
	}
	base = strings.TrimRight(base, "/")
	if !strings.HasSuffix(base, "/api/v4") {
		base += "/api/v4"
	}
	return &Cliente{Base: base, Token: token, HTTP: &http.Client{Timeout: 60 * time.Second}}
}

type Erro struct {
	Status int
	Msg    string
}

func (e *Erro) Error() string { return fmt.Sprintf("GitLab %d: %s", e.Status, e.Msg) }

func (c *Cliente) req(metodo, caminho string, corpo, saida any) error {
	b, err := c.bruto(metodo, caminho, corpo)
	if err != nil || saida == nil {
		return err
	}
	return json.Unmarshal(b, saida)
}

func (c *Cliente) bruto(metodo, caminho string, corpo any) ([]byte, error) {
	var r io.Reader
	if corpo != nil {
		j, err := json.Marshal(corpo)
		if err != nil {
			return nil, err
		}
		r = bytes.NewReader(j)
	}
	q, err := http.NewRequest(metodo, c.Base+caminho, r)
	if err != nil {
		return nil, err
	}
	q.Header.Set("PRIVATE-TOKEN", c.Token)
	if corpo != nil {
		q.Header.Set("Content-Type", "application/json")
	}
	res, err := c.HTTP.Do(q) // #nosec G704 -- destino: a instância do GitLab configurada pelo operador
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 256<<20))
	if res.StatusCode >= 300 {
		var m struct {
			Message any    `json:"message"`
			Error   string `json:"error"`
		}
		_ = json.Unmarshal(b, &m)
		msg := m.Error
		if m.Message != nil {
			msg = fmt.Sprint(m.Message)
		}
		if msg == "" {
			msg = http.StatusText(res.StatusCode)
		}
		return nil, &Erro{res.StatusCode, msg}
	}
	return b, nil
}

func pid(caminho string) string { return url.PathEscape(caminho) }

type Projeto struct {
	ID           int64  `json:"id"`
	Caminho      string `json:"path_with_namespace"`
	BranchPadrao string `json:"default_branch"`
	Visibilidade string `json:"visibility"`
	URL          string `json:"web_url"`
	Permissoes   struct {
		Projeto *struct {
			Nivel int `json:"access_level"`
		} `json:"project_access"`
		Grupo *struct {
			Nivel int `json:"access_level"`
		} `json:"group_access"`
	} `json:"permissions"`
}

// Mantenedor: nível 40 (Maintainer) ou mais no projeto ou no grupo; é o que protege branch.
func (p Projeto) Mantenedor() bool {
	n := 0
	if p.Permissoes.Projeto != nil {
		n = p.Permissoes.Projeto.Nivel
	}
	if p.Permissoes.Grupo != nil && p.Permissoes.Grupo.Nivel > n {
		n = p.Permissoes.Grupo.Nivel
	}
	return n >= 40
}

func (c *Cliente) Projeto(caminho string) (*Projeto, error) {
	var p Projeto
	return &p, c.req("GET", "/projects/"+pid(caminho), nil, &p)
}

// Projetos: os projetos em que a conta é ao menos Developer (pode abrir MR).
func (c *Cliente) Projetos() ([]Projeto, error) {
	var ps []Projeto
	return ps, c.req("GET", "/projects?membership=true&min_access_level=30&archived=false&order_by=last_activity_at&per_page=100", nil, &ps)
}

// Codigo: tarball da ref (raiz <projeto>-<sha>-<sha>/, como o do GitHub).
func (c *Cliente) Codigo(caminho, ref string) ([]byte, error) {
	return c.bruto("GET", "/projects/"+pid(caminho)+"/repository/archive.tar.gz?sha="+url.QueryEscape(ref), nil)
}

func (c *Cliente) ExisteArquivo(caminho, arquivo, ref string) (bool, error) {
	_, err := c.bruto("HEAD", "/projects/"+pid(caminho)+"/repository/files/"+url.PathEscape(arquivo)+"?ref="+url.QueryEscape(ref), nil)
	if e, ok := err.(*Erro); ok && e.Status == http.StatusNotFound {
		return false, nil
	}
	return err == nil, err
}

func (c *Cliente) ExisteBranch(caminho, branch string) (bool, error) {
	_, err := c.bruto("GET", "/projects/"+pid(caminho)+"/repository/branches/"+url.PathEscape(branch), nil)
	if e, ok := err.(*Erro); ok && e.Status == http.StatusNotFound {
		return false, nil
	}
	return err == nil, err
}

func (c *Cliente) CriarBranch(caminho, branch, ref string) error {
	return c.req("POST", "/projects/"+pid(caminho)+"/repository/branches", map[string]string{"branch": branch, "ref": ref}, nil)
}

// Arquivo a gravar num commit.
type Arquivo struct {
	Caminho  string
	Conteudo string
}

// Commitar grava os arquivos na branch numa única operação. Branch nova nasce de partida.
func (c *Cliente) Commitar(caminho, branch, partida, mensagem string, arqs []Arquivo) (string, error) {
	existe, err := c.ExisteBranch(caminho, branch)
	if err != nil {
		return "", err
	}
	ref := branch
	if !existe {
		ref = partida
	}
	var acoes []map[string]string
	for _, a := range arqs {
		ha, err := c.ExisteArquivo(caminho, a.Caminho, ref)
		if err != nil {
			return "", err
		}
		acao := "create"
		if ha {
			acao = "update"
		}
		acoes = append(acoes, map[string]string{"action": acao, "file_path": a.Caminho, "content": a.Conteudo})
	}
	corpo := map[string]any{"branch": branch, "commit_message": mensagem, "actions": acoes}
	if !existe {
		corpo["start_branch"] = partida
	}
	var r struct {
		ID string `json:"id"`
	}
	return r.ID, c.req("POST", "/projects/"+pid(caminho)+"/repository/commits", corpo, &r)
}

type MR struct {
	IID    int    `json:"iid"`
	URL    string `json:"web_url"`
	Estado string `json:"state"`
}

// AbrirMR abre o MR ou devolve o que já está aberto da mesma branch.
func (c *Cliente) AbrirMR(caminho, origem, destino, titulo, descricao string) (*MR, error) {
	var abertos []MR
	if err := c.req("GET", "/projects/"+pid(caminho)+"/merge_requests?state=opened&source_branch="+url.QueryEscape(origem), nil, &abertos); err != nil {
		return nil, err
	}
	if len(abertos) > 0 {
		return &abertos[0], nil
	}
	var m MR
	return &m, c.req("POST", "/projects/"+pid(caminho)+"/merge_requests", map[string]any{
		"source_branch": origem, "target_branch": destino, "title": titulo, "description": descricao, "remove_source_branch": true,
	}, &m)
}

// ProtegerBranch: ninguém faz push direto (0), merge só Maintainer (40), sem force push.
// Proteção já existente é refeita com essas regras.
func (c *Cliente) ProtegerBranch(caminho, branch string) error {
	_, err := c.bruto("DELETE", "/projects/"+pid(caminho)+"/protected_branches/"+url.PathEscape(branch), nil)
	if e, ok := err.(*Erro); err != nil && !(ok && e.Status == http.StatusNotFound) {
		return err
	}
	return c.req("POST", "/projects/"+pid(caminho)+"/protected_branches", map[string]any{
		"name": branch, "push_access_level": 0, "merge_access_level": 40, "allow_force_push": false,
	}, nil)
}

// ExigirPipelineVerde: MR só entra com pipeline verde (pipeline pulada não vale).
func (c *Cliente) ExigirPipelineVerde(caminho string) error {
	return c.req("PUT", "/projects/"+pid(caminho), map[string]any{
		"only_allow_merge_if_pipeline_succeeds": true, "allow_merge_on_skipped_pipeline": false,
	}, nil)
}
