package github

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// ---------- deploys (Vercel, Netlify... publicam o resultado como deployment do GitHub) ----------

type Deploy struct {
	ID       int64     `json:"id"`
	Sha      string    `json:"sha"`
	Ref      string    `json:"ref"`
	Ambiente string    `json:"environment"`
	CriadoEm time.Time `json:"created_at"`
	Criador  struct {
		Login string `json:"login"`
	} `json:"creator"`
}

type StatusDeploy struct {
	Estado    string `json:"state"`
	Descricao string `json:"description"`
	URL       string `json:"target_url"`
}

func (c *Cliente) Deploys(nome string, n int) ([]Deploy, error) {
	var d []Deploy
	return d, c.req("GET", fmt.Sprintf("/repos/%s/deployments?per_page=%d", nome, n), nil, &d)
}

// UltimoStatus devolve o status mais recente do deploy (vazio se ainda não houver).
func (c *Cliente) UltimoStatus(nome string, id int64) (StatusDeploy, error) {
	var s []StatusDeploy
	if err := c.req("GET", fmt.Sprintf("/repos/%s/deployments/%d/statuses?per_page=1", nome, id), nil, &s); err != nil || len(s) == 0 {
		return StatusDeploy{}, err
	}
	return s[0], nil
}

type Commit struct {
	Sha    string `json:"sha"`
	URL    string `json:"html_url"`
	Commit struct {
		Mensagem string `json:"message"`
		Autor    struct {
			Nome  string    `json:"name"`
			Email string    `json:"email"`
			Data  time.Time `json:"date"`
		} `json:"author"`
		Arvore struct {
			Sha string `json:"sha"`
		} `json:"tree"`
	} `json:"commit"`
	// Autor é a conta do GitHub ligada ao e-mail do commit; nil quando o e-mail não é de ninguém.
	Autor *struct {
		Login string `json:"login"`
	} `json:"author"`
}

// Commits: os n mais recentes de uma ref (vazia = branch padrão).
func (c *Cliente) Commits(nome, ref string, n int) ([]Commit, error) {
	var cs []Commit
	q := fmt.Sprintf("/repos/%s/commits?per_page=%d", nome, n)
	if ref != "" {
		q += "&sha=" + url.QueryEscape(ref)
	}
	return cs, c.req("GET", q, nil, &cs)
}

func (c *Cliente) Commit(nome, ref string) (Commit, error) {
	var x Commit
	return x, c.req("GET", "/repos/"+nome+"/commits/"+ref, nil, &x)
}

// CommitVazio (sem uso no momento) cria na branch um commit sem mudanças, com a conta do token como autora, e avança a
// branch só se for fast-forward (nunca reescreve histórico).
func (c *Cliente) CommitVazio(nome, branch, mensagem string) (string, error) {
	topo, err := c.Commit(nome, "refs/heads/"+branch)
	if err != nil {
		return "", err
	}
	var novo struct {
		Sha string `json:"sha"`
	}
	if err := c.req("POST", "/repos/"+nome+"/git/commits", map[string]any{"message": mensagem, "tree": topo.Commit.Arvore.Sha, "parents": []string{topo.Sha}}, &novo); err != nil {
		return "", err
	}
	return novo.Sha, c.req("PATCH", "/repos/"+nome+"/git/refs/heads/"+branch, map[string]any{"sha": novo.Sha, "force": false}, nil)
}

// ---------- jobs e logs de uma execução ----------

type Job struct {
	ID        int64     `json:"id"`
	Nome      string    `json:"name"`
	Status    string    `json:"status"`
	Resultado string    `json:"conclusion"`
	URL       string    `json:"html_url"`
	Inicio    time.Time `json:"started_at"`
	Fim       time.Time `json:"completed_at"`
}

func (c *Cliente) Jobs(nome string, execucao int64) ([]Job, error) {
	var r struct {
		Jobs []Job `json:"jobs"`
	}
	return r.Jobs, c.req("GET", fmt.Sprintf("/repos/%s/actions/runs/%d/jobs?per_page=100", nome, execucao), nil, &r)
}

// LogJob devolve o texto do log (o GitHub redireciona para outro host sem o Authorization).
func (c *Cliente) LogJob(nome string, job int64) (string, error) {
	q, err := http.NewRequest("GET", fmt.Sprintf("%s/repos/%s/actions/jobs/%d/logs", c.Base, nome, job), nil)
	if err != nil {
		return "", err
	}
	q.Header.Set("Authorization", "Bearer "+c.Token)
	res, err := c.HTTP.Do(q) // #nosec G704 -- destino fixo: API do GitHub
	if err != nil {
		return "", err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != 200 {
		return "", &ErroAPI{res.StatusCode, "log do job"}
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	return string(b), err
}

type StatusCommit struct {
	Contexto  string    `json:"context"`
	Estado    string    `json:"state"`
	Descricao string    `json:"description"`
	URL       string    `json:"target_url"`
	CriadoEm  time.Time `json:"created_at"`
}

// StatusDaRef: status de commit (Vercel, Netlify... publicam o deploy assim) da ref; "HEAD" = branch padrão.
func (c *Cliente) StatusDaRef(nome, ref string) ([]StatusCommit, error) {
	var ss []StatusCommit
	return ss, c.req("GET", fmt.Sprintf("/repos/%s/commits/%s/statuses?per_page=50", nome, url.PathEscape(ref)), nil, &ss)
}

func (c *Cliente) Branches(nome string) ([]string, error) {
	var bs []struct {
		Nome string `json:"name"`
	}
	if err := c.req("GET", "/repos/"+nome+"/branches?per_page=100", nil, &bs); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(bs))
	for _, b := range bs {
		out = append(out, b.Nome)
	}
	return out, nil
}
