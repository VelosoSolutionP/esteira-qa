// Package bi junta, para o painel, o que a esteira produziu no GitHub: os artefatos qa-relatorio
// (decisão + métricas de cada rodada do portão) e as execuções do workflow. Artefato é imutável:
// cada um é lido uma vez e guardado em disco; o resto tem cache curto em memória.
package bi

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/VelosoSolutionP/esteira-qa/internal/github"
	"github.com/VelosoSolutionP/esteira-qa/internal/nucleo"
	"github.com/VelosoSolutionP/esteira-qa/internal/portao"
)

type Rodada struct {
	Repo             string                `json:"repo"`
	Artefato         int64                 `json:"artefato"`
	Execucao         int64                 `json:"execucao"`
	Branch           string                `json:"branch"`
	Sha              string                `json:"sha"`
	Em               time.Time             `json:"em"`
	Aprovado         bool                  `json:"aprovado"`
	Veredito         string                `json:"veredito"`
	Barreiras        []portao.Motivo       `json:"barreiras"`
	Avisos           []portao.Motivo       `json:"avisos"`
	PorStatus        map[nucleo.Status]int `json:"porStatus"`
	TaxaAprovacao    *float64              `json:"taxaAprovacao"`
	Cobertura        *float64              `json:"cobertura"`
	DefeitosAbertos  map[string]int        `json:"defeitosAbertos"`
	Cenarios         int                   `json:"cenarios"`
	Instaveis        []string              `json:"instaveis"`
	FalhasSemTriagem []string              `json:"falhasSemTriagem"`
	Falhas           []string              `json:"falhas"` // títulos dos cenários com falha
	Cabeca           string                `json:"cabeca"`
}

type ExecucaoCI struct {
	Repo      string    `json:"repo"`
	ID        int64     `json:"id"`
	Branch    string    `json:"branch"`
	Evento    string    `json:"evento"`
	Status    string    `json:"status"`
	Conclusao string    `json:"conclusao"`
	Em        time.Time `json:"em"`
	Duracao   float64   `json:"duracaoS"`
	URL       string    `json:"url"`
	Titulo    string    `json:"titulo"`
	PR        int       `json:"pr,omitempty"`
}

type Repo struct {
	Nome    string  `json:"nome"`
	URL     string  `json:"url"`
	Privado bool    `json:"privado"`
	Ultima  *Rodada `json:"ultima,omitempty"`
}

type Painel struct {
	Usuario      github.Usuario `json:"usuario"`
	Repos        []Repo         `json:"repos"`
	Rodadas      []Rodada       `json:"rodadas"`
	Execucoes    []ExecucaoCI   `json:"execucoes"`
	AtualizadoEm time.Time      `json:"atualizadoEm"`
	Saude        []Saude        `json:"saude"`
	Erros        []string       `json:"erros,omitempty"`
}

type Coletor struct {
	GH     *github.Cliente
	Pasta  string // cache em disco dos artefatos lidos
	Extras func() []string

	mu     sync.Mutex
	cache  *Painel
	quando time.Time
}

const ttl = 2 * time.Minute

func (c *Coletor) Painel(forcar bool) (*Painel, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !forcar && c.cache != nil && time.Since(c.quando) < ttl {
		return c.cache, nil
	}
	p, err := c.coletar()
	if err != nil {
		return nil, err
	}
	c.cache, c.quando = p, time.Now()
	return p, nil
}

func (c *Coletor) coletar() (*Painel, error) {
	eu, err := c.GH.Eu()
	if err != nil {
		return nil, err
	}
	repos, err := c.GH.Repos()
	if err != nil {
		return nil, err
	}
	p := &Painel{Usuario: eu, AtualizadoEm: time.Now().UTC(), Rodadas: []Rodada{}, Execucoes: []ExecucaoCI{}, Repos: []Repo{}, Saude: []Saude{}}
	extras := map[string]bool{}
	if c.Extras != nil {
		for _, x := range c.Extras() {
			extras[x] = true
		}
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for _, r := range repos {
		if r.Arquivado {
			continue
		}
		wg.Add(1)
		go func(r github.Repo) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			rods, err := c.rodadas(r.NomeCompleto)
			if err != nil {
				mu.Lock()
				p.Erros = append(p.Erros, r.NomeCompleto+": "+err.Error())
				mu.Unlock()
				return
			}
			if len(rods) == 0 && !extras[r.NomeCompleto] {
				return
			}
			exs, err := c.GH.Execucoes(r.NomeCompleto, 60)
			ex := make([]ExecucaoCI, 0, len(exs))
			if err == nil {
				for _, e := range exs {
					x := ExecucaoCI{Repo: r.NomeCompleto, ID: e.ID, Branch: e.Branch, Evento: e.Evento, Status: e.Status,
						Conclusao: e.Conclusao, Em: e.CriadaEm, URL: e.URL, Titulo: e.Titulo}
					if !e.IniciadaEm.IsZero() && e.Status == "completed" {
						x.Duracao = e.AtualizadaEm.Sub(e.IniciadaEm).Seconds()
					}
					if len(e.PRs) > 0 {
						x.PR = e.PRs[0].Numero
					}
					ex = append(ex, x)
				}
			}
			rp := Repo{Nome: r.NomeCompleto, URL: r.URL, Privado: r.Privado}
			if len(rods) > 0 {
				u := rods[0]
				rp.Ultima = &u
			}
			sd := c.saude(r.NomeCompleto, exs, rp.Ultima)
			sd.Linguagem, sd.Privado = r.Linguagem, r.Privado
			mu.Lock()
			p.Saude = append(p.Saude, sd)
			p.Repos = append(p.Repos, rp)
			p.Rodadas = append(p.Rodadas, rods...)
			p.Execucoes = append(p.Execucoes, ex...)
			mu.Unlock()
		}(r)
	}
	wg.Wait()
	sort.Slice(p.Repos, func(i, j int) bool { return p.Repos[i].Nome < p.Repos[j].Nome })
	sort.Slice(p.Saude, func(i, j int) bool { return p.Saude[i].Indice < p.Saude[j].Indice })
	sort.Slice(p.Rodadas, func(i, j int) bool { return p.Rodadas[i].Em.After(p.Rodadas[j].Em) })
	sort.Slice(p.Execucoes, func(i, j int) bool { return p.Execucoes[i].Em.After(p.Execucoes[j].Em) })
	sort.Strings(p.Erros)
	return p, nil
}

func (c *Coletor) rodadas(repo string) ([]Rodada, error) {
	arts, err := c.GH.Artefatos(repo, "qa-relatorio")
	if err != nil {
		if github.EhNaoEncontrado(err) {
			return nil, nil
		}
		return nil, err
	}
	out := []Rodada{}
	for _, a := range arts {
		if a.Expirado {
			continue
		}
		r, err := c.rodada(repo, a)
		if err != nil {
			continue // artefato sem decisão legível (versão antiga do eqa): fica de fora
		}
		for i, f := range r.Falhas { // rodadas antigas guardaram nomes escapados duas vezes
			r.Falhas[i] = html.UnescapeString(f)
		}
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Em.After(out[j].Em) })
	return out, nil
}

func (c *Coletor) rodada(repo string, a github.Artefato) (*Rodada, error) {
	arq := filepath.Join(c.Pasta, strings.ReplaceAll(repo, "/", "__")+fmt.Sprintf("-%d.json", a.ID))
	if b, err := os.ReadFile(arq); err == nil { // #nosec G304 -- nome montado aqui (repo do GitHub + id numérico)
		var r Rodada
		if json.Unmarshal(b, &r) == nil {
			return &r, nil
		}
	}
	z, err := c.GH.BaixarArtefato(repo, a.ID)
	if err != nil {
		return nil, err
	}
	d, err := lerDecisao(z)
	if err != nil {
		return nil, err
	}
	m := d.Metricas
	r := &Rodada{Repo: repo, Artefato: a.ID, Execucao: a.Execucao.ID, Branch: a.Execucao.HeadBranch, Sha: a.Execucao.HeadSha,
		Em: a.CriadoEm, Aprovado: d.Aprovado, Veredito: m.Veredito, Barreiras: d.Barreiras, Avisos: d.Avisos,
		PorStatus: m.PorStatus, TaxaAprovacao: m.TaxaAprovacao, Cobertura: m.Cobertura, DefeitosAbertos: m.DefeitosAbertos,
		Cenarios: m.Totais.Cenarios, Instaveis: m.Instaveis, FalhasSemTriagem: m.FalhasSemTriagem, Cabeca: m.Cabeca}
	for _, cn := range m.Cenarios {
		if cn.Status == nucleo.Falhou {
			r.Falhas = append(r.Falhas, cn.Titulo)
		}
	}
	if err := os.MkdirAll(c.Pasta, 0o750); err == nil {
		if b, err := json.Marshal(r); err == nil {
			_ = os.WriteFile(arq, b, 0o600) // cache: se falhar, lê de novo da próxima vez
		}
	}
	return r, nil
}

func lerDecisao(z []byte) (*portao.Decisao, error) {
	zr, err := zip.NewReader(bytes.NewReader(z), int64(len(z)))
	if err != nil {
		return nil, err
	}
	for _, f := range zr.File {
		if f.Name != "decisao.json" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(io.LimitReader(rc, 64<<20))
		_ = rc.Close()
		if err != nil {
			return nil, err
		}
		var d portao.Decisao
		return &d, json.Unmarshal(b, &d)
	}
	return nil, fmt.Errorf("artefato sem decisao.json")
}
