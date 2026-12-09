// Package azure é o cliente da API REST do Azure DevOps (Azure Repos + Pipelines + políticas de
// branch) que a fábrica usa: ler o repositório, baixar o código, commitar a esteira, registrar o
// pipeline, abrir o PR e travar o merge com a política "Build validation".
package azure

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const versao = "api-version=7.1"

// tipo de política "Build" (Build validation), fixo no Azure DevOps
const politicaBuild = "0609b952-1397-4640-95ec-e00a01b2c241"

type Cliente struct {
	Base  string // https://dev.azure.com/<organização>
	Token string // PAT com Code (Read, write & manage) e Build (Read & execute)
	HTTP  *http.Client
}

func Novo(organizacao, token string) *Cliente {
	base := organizacao
	// nome da organização (dev.azure.com) ou URL completa (Azure DevOps Server próprio)
	if !strings.HasPrefix(base, "https://") && !strings.HasPrefix(base, "http://") {
		base = "https://dev.azure.com/" + organizacao
	}
	return &Cliente{Base: strings.TrimRight(base, "/"), Token: token, HTTP: &http.Client{Timeout: 60 * time.Second}}
}

type Erro struct {
	Status int
	Msg    string
}

func (e *Erro) Error() string { return fmt.Sprintf("Azure DevOps %d: %s", e.Status, e.Msg) }

func (c *Cliente) bruto(metodo, caminho string, corpo any) ([]byte, error) {
	var r io.Reader
	if corpo != nil {
		j, err := json.Marshal(corpo)
		if err != nil {
			return nil, err
		}
		r = bytes.NewReader(j)
	}
	sep := "?"
	if strings.Contains(caminho, "?") {
		sep = "&"
	}
	q, err := http.NewRequest(metodo, c.Base+caminho+sep+versao, r)
	if err != nil {
		return nil, err
	}
	q.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(":"+c.Token)))
	if corpo != nil {
		q.Header.Set("Content-Type", "application/json")
	}
	res, err := c.HTTP.Do(q) // #nosec G704 -- destino: a organização do Azure DevOps configurada pelo operador
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 256<<20))
	// PAT inválido: o Azure DevOps responde 203 com a página de login em vez de 401
	if res.StatusCode == http.StatusNonAuthoritativeInfo || strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") {
		return nil, &Erro{http.StatusUnauthorized, "token recusado (confira o PAT e a organização)"}
	}
	if res.StatusCode >= 300 {
		var m struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(b, &m)
		if m.Message == "" {
			m.Message = http.StatusText(res.StatusCode)
		}
		return nil, &Erro{res.StatusCode, m.Message}
	}
	return b, nil
}

func (c *Cliente) req(metodo, caminho string, corpo, saida any) error {
	b, err := c.bruto(metodo, caminho, corpo)
	if err != nil || saida == nil {
		return err
	}
	return json.Unmarshal(b, saida)
}

func esc(s string) string { return url.PathEscape(s) }

type Repo struct {
	ID           string `json:"id"`
	Nome         string `json:"name"`
	BranchPadrao string `json:"defaultBranch"` // refs/heads/main
	URL          string `json:"webUrl"`
	Projeto      struct {
		ID   string `json:"id"`
		Nome string `json:"name"`
	} `json:"project"`
}

// Padrao: nome curto da branch padrão (main).
func (r Repo) Padrao() string { return strings.TrimPrefix(r.BranchPadrao, "refs/heads/") }

func (c *Cliente) Repo(projeto, repo string) (*Repo, error) {
	var r Repo
	return &r, c.req("GET", "/"+esc(projeto)+"/_apis/git/repositories/"+esc(repo), nil, &r)
}

func (c *Cliente) Repos(projeto string) ([]Repo, error) {
	var r struct {
		Valor []Repo `json:"value"`
	}
	return r.Valor, c.req("GET", "/"+esc(projeto)+"/_apis/git/repositories", nil, &r)
}

// Codigo: zip da branch inteira.
func (c *Cliente) Codigo(projeto, repoID, branch string) ([]byte, error) {
	return c.bruto("GET", "/"+esc(projeto)+"/_apis/git/repositories/"+repoID+
		"/items?path=/&recursionLevel=Full&$format=zip&download=true&versionDescriptor.versionType=branch&versionDescriptor.version="+url.QueryEscape(branch), nil)
}

// Ponta: sha da branch ("" se não existe).
func (c *Cliente) Ponta(projeto, repoID, branch string) (string, error) {
	var r struct {
		Valor []struct {
			Nome string `json:"name"`
			Sha  string `json:"objectId"`
		} `json:"value"`
	}
	if err := c.req("GET", "/"+esc(projeto)+"/_apis/git/repositories/"+repoID+"/refs?filter="+url.QueryEscape("heads/"+branch), nil, &r); err != nil {
		return "", err
	}
	for _, x := range r.Valor {
		if x.Nome == "refs/heads/"+branch {
			return x.Sha, nil
		}
	}
	return "", nil
}

func (c *Cliente) existeItem(projeto, repoID, caminho, branch string) (bool, error) {
	_, err := c.bruto("GET", "/"+esc(projeto)+"/_apis/git/repositories/"+repoID+"/items?path="+url.QueryEscape("/"+caminho)+
		"&versionDescriptor.versionType=branch&versionDescriptor.version="+url.QueryEscape(branch), nil)
	if e, ok := err.(*Erro); ok && e.Status == http.StatusNotFound {
		return false, nil
	}
	return err == nil, err
}

type Arquivo struct {
	Caminho  string
	Conteudo string
}

// CriarBranchSeFaltar cria branch a partir de outra (para os ambientes dev e hml).
func (c *Cliente) CriarBranchSeFaltar(projeto, repoID, branch, de string) (bool, error) {
	if sha, err := c.Ponta(projeto, repoID, branch); err != nil || sha != "" {
		return false, err
	}
	base, err := c.Ponta(projeto, repoID, de)
	if err != nil {
		return false, err
	}
	if base == "" {
		return false, fmt.Errorf("branch %s não existe", de)
	}
	return true, c.req("POST", "/"+esc(projeto)+"/_apis/git/repositories/"+repoID+"/refs", []map[string]string{
		{"name": "refs/heads/" + branch, "oldObjectId": strings.Repeat("0", 40), "newObjectId": base},
	}, nil)
}

// Commitar grava os arquivos num push só. Branch nova nasce de partida.
func (c *Cliente) Commitar(projeto, repoID, branch, partida, mensagem string, arqs []Arquivo) error {
	atual, err := c.Ponta(projeto, repoID, branch)
	if err != nil {
		return err
	}
	ref := branch
	antigo := atual
	if atual == "" {
		ref = partida
		if antigo, err = c.Ponta(projeto, repoID, partida); err != nil {
			return err
		}
		if antigo == "" {
			return fmt.Errorf("branch %s não existe", partida)
		}
	}
	var mudancas []map[string]any
	for _, a := range arqs {
		tem, err := c.existeItem(projeto, repoID, a.Caminho, ref)
		if err != nil {
			return err
		}
		tipo := "add"
		if tem {
			tipo = "edit"
		}
		mudancas = append(mudancas, map[string]any{
			"changeType": tipo, "item": map[string]string{"path": "/" + a.Caminho},
			"newContent": map[string]string{"content": a.Conteudo, "contentType": "rawtext"},
		})
	}
	return c.req("POST", "/"+esc(projeto)+"/_apis/git/repositories/"+repoID+"/pushes", map[string]any{
		"refUpdates": []map[string]string{{"name": "refs/heads/" + branch, "oldObjectId": antigo}},
		"commits":    []map[string]any{{"comment": mensagem, "changes": mudancas}},
	}, nil)
}

type PR struct {
	ID     int    `json:"pullRequestId"`
	Estado string `json:"status"`
	Titulo string `json:"title"`
}

// AbrirPR abre o PR ou devolve o que já está aberto da mesma branch.
func (c *Cliente) AbrirPR(projeto, repoID, origem, destino, titulo, descricao string) (*PR, error) {
	var abertos struct {
		Valor []PR `json:"value"`
	}
	if err := c.req("GET", "/"+esc(projeto)+"/_apis/git/repositories/"+repoID+"/pullrequests?searchCriteria.status=active&searchCriteria.sourceRefName="+
		url.QueryEscape("refs/heads/"+origem), nil, &abertos); err != nil {
		return nil, err
	}
	if len(abertos.Valor) > 0 {
		return &abertos.Valor[0], nil
	}
	var p PR
	return &p, c.req("POST", "/"+esc(projeto)+"/_apis/git/repositories/"+repoID+"/pullrequests", map[string]string{
		"sourceRefName": "refs/heads/" + origem, "targetRefName": "refs/heads/" + destino, "title": titulo, "description": descricao,
	}, &p)
}

// Pipeline registra (ou reaproveita) o pipeline YAML do repositório e devolve o id dele.
func (c *Cliente) Pipeline(projeto, repoID, nome, arquivo string) (int, error) {
	var lista struct {
		Valor []struct {
			ID   int    `json:"id"`
			Nome string `json:"name"`
		} `json:"value"`
	}
	if err := c.req("GET", "/"+esc(projeto)+"/_apis/pipelines", nil, &lista); err != nil {
		return 0, err
	}
	for _, p := range lista.Valor {
		if p.Nome == nome {
			return p.ID, nil
		}
	}
	var r struct {
		ID int `json:"id"`
	}
	return r.ID, c.req("POST", "/"+esc(projeto)+"/_apis/pipelines", map[string]any{
		"name": nome, "folder": "\\",
		"configuration": map[string]any{"type": "yaml", "path": "/" + arquivo,
			"repository": map[string]string{"id": repoID, "type": "azureReposGit"}},
	}, &r)
}

// ExigirBuild: política de branch bloqueante — o PR só completa com o pipeline verde, e com uma
// política ativa a branch deixa de aceitar push direto (só por PR).
func (c *Cliente) ExigirBuild(projeto, repoID, branch string, pipelineID int) error {
	var lista struct {
		Valor []struct {
			ID       int                 `json:"id"`
			Tipo     struct{ ID string } `json:"type"`
			Settings struct {
				Definicao int `json:"buildDefinitionId"`
				Escopo    []struct {
					Repo string `json:"repositoryId"`
					Ref  string `json:"refName"`
				} `json:"scope"`
			} `json:"settings"`
		} `json:"value"`
	}
	if err := c.req("GET", "/"+esc(projeto)+"/_apis/policy/configurations", nil, &lista); err != nil {
		return err
	}
	for _, p := range lista.Valor {
		if p.Tipo.ID != politicaBuild || p.Settings.Definicao != pipelineID {
			continue
		}
		for _, s := range p.Settings.Escopo {
			if s.Repo == repoID && s.Ref == "refs/heads/"+branch {
				return nil // já existe
			}
		}
	}
	return c.req("POST", "/"+esc(projeto)+"/_apis/policy/configurations", map[string]any{
		"isEnabled": true, "isBlocking": true,
		"type": map[string]string{"id": politicaBuild},
		"settings": map[string]any{
			"buildDefinitionId": pipelineID, "displayName": "esteira-ok", "queueOnSourceUpdateOnly": true,
			"manualQueueOnly": false, "validDuration": 0,
			"scope": []map[string]string{{"repositoryId": repoID, "refName": "refs/heads/" + branch, "matchKind": "exact"}},
		},
	}, nil)
}
