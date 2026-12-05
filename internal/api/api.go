// Package api executa especificações HTTP declarativas (JSON) e grava cada cenário como uma
// execução com a troca completa (requisição, resposta, verificações) como evidência.
package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/VelosoSolutionP/esteira-qa/internal/config"
	"github.com/VelosoSolutionP/esteira-qa/internal/nucleo"
)

type Spec struct {
	Nome       string            `json:"nome"`
	Ambiente   string            `json:"ambiente,omitempty"`
	Url        string            `json:"url,omitempty"`
	Variaveis  map[string]string `json:"variaveis,omitempty"`
	Cabecalhos map[string]string `json:"cabecalhos,omitempty"`
	Passos     []Passo           `json:"passos"`
}

type Passo struct {
	Cenario       string            `json:"cenario,omitempty"` // ID (CEN-001) ou chave; vazio = cria pelo nome
	Nome          string            `json:"nome"`
	Metodo        string            `json:"metodo,omitempty"`
	Caminho       string            `json:"caminho"`
	Cabecalhos    map[string]string `json:"cabecalhos,omitempty"`
	JSON          any               `json:"json,omitempty"`
	Corpo         string            `json:"corpo,omitempty"`
	TempoLimiteMs int               `json:"tempoLimiteMs,omitempty"`
	Espera        Espera            `json:"espera"`
	Captura       map[string]string `json:"captura,omitempty"`
}

type Espera struct {
	Status     int               `json:"status,omitempty"`
	StatusEm   []int             `json:"statusEm,omitempty"`
	TempoMaxMs int64             `json:"tempoMaxMs,omitempty"`
	JSON       map[string]any    `json:"json,omitempty"`      // $.caminho: valor esperado
	Existe     []string          `json:"existe,omitempty"`    // $.caminho presente
	Ausente    []string          `json:"ausente,omitempty"`   // $.caminho não pode existir (ex.: senha na resposta)
	Tipo       map[string]string `json:"tipo,omitempty"`      // $.caminho: string|number|boolean|array|object|null
	Cabecalho  map[string]string `json:"cabecalho,omitempty"` // nome: valor exato, ou ~trecho
	Contem     []string          `json:"contem,omitempty"`
	NaoContem  []string          `json:"naoContem,omitempty"`
	Regex      string            `json:"regex,omitempty"`
}

type Verificacao struct {
	Nome     string `json:"nome"`
	Ok       bool   `json:"ok"`
	Esperado any    `json:"esperado,omitempty"`
	Obtido   any    `json:"obtido,omitempty"`
}

type Troca struct {
	Passo         string            `json:"passo"`
	Metodo        string            `json:"metodo"`
	URL           string            `json:"url"`
	CabecalhosReq map[string]string `json:"cabecalhosRequisicao,omitempty"`
	CorpoReq      string            `json:"corpoRequisicao,omitempty"`
	Status        int               `json:"status,omitempty"`
	CabecalhosRes map[string]string `json:"cabecalhosResposta,omitempty"`
	CorpoRes      string            `json:"corpoResposta,omitempty"`
	DuracaoMs     int64             `json:"duracaoMs"`
	Erro          string            `json:"erro,omitempty"`
	Verificacoes  []Verificacao     `json:"verificacoes"`
	Em            string            `json:"em"`
}

type ResultadoCenario struct {
	Cenario  string        `json:"cenario"`
	Execucao string        `json:"execucao"`
	Status   nucleo.Status `json:"status"`
	Trocas   []Troca       `json:"trocas"`
}

type Runner struct {
	Cfg     *config.Config
	Cliente *http.Client
	Env     func(string) string
}

var sensivel = regexp.MustCompile(`(?i)^(authorization|cookie|set-cookie|x-api-key|proxy-authorization|x-auth-token)$`)

func (r Runner) Executar(s *nucleo.Sessao, caminhoSpec string) ([]ResultadoCenario, error) {
	b, err := os.ReadFile(caminhoSpec) // #nosec G304 -- caminho informado por quem roda a CLI
	if err != nil {
		return nil, err
	}
	var sp Spec
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&sp); err != nil {
		return nil, fmt.Errorf("%s: %w", caminhoSpec, err)
	}
	if r.Env == nil {
		r.Env = os.Getenv
	}
	if r.Cliente == nil {
		r.Cliente = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	base := sp.Url
	if sp.Ambiente != "" {
		a, ok := r.Cfg.Ambiente(sp.Ambiente)
		if !ok {
			return nil, fmt.Errorf("ambiente %q não está no qa.ini", sp.Ambiente)
		}
		if base == "" {
			base = a.URL
		}
	}
	if base == "" {
		return nil, errors.New("spec sem 'ambiente' nem 'url'")
	}
	amb, err := r.Cfg.AutorizarURL(base)
	if err != nil {
		return nil, err
	}
	// Antes de qualquer requisição: escrita só em ambiente que permite.
	for _, p := range sp.Passos {
		if m := metodo(p); m != "GET" && m != "HEAD" && m != "OPTIONS" && !amb.PermiteEscrita {
			return nil, fmt.Errorf("passo %q usa %s, mas o ambiente %s não tem PermiteEscrita=sim", p.Nome, m, amb.Nome)
		}
	}

	vars := map[string]string{}
	for k, v := range sp.Variaveis {
		vars[k] = v
	}
	segredos := map[string]bool{}
	var ordem []string
	porCenario := map[string]*ResultadoCenario{}
	for _, p := range sp.Passos {
		cid, err := r.cenario(s, sp, p)
		if err != nil {
			return nil, err
		}
		rc := porCenario[cid]
		if rc == nil {
			rc = &ResultadoCenario{Cenario: cid}
			porCenario[cid] = rc
			ordem = append(ordem, cid)
		}
		t, corpo := r.trocar(base, sp, p, vars, segredos)
		for nome, expr := range p.Captura {
			if v, ok := Caminho(corpo, expr); ok {
				vars[nome] = fmt.Sprint(v)
			}
		}
		rc.Trocas = append(rc.Trocas, t)
	}

	var out []ResultadoCenario
	for _, cid := range ordem {
		rc := porCenario[cid]
		rc.Status = nucleo.Passou
		var notas []string
		for _, t := range rc.Trocas {
			if t.Erro != "" {
				// serviço inacessível não é defeito do produto: bloqueado, com o motivo.
				rc.Status = nucleo.Bloqueado
				notas = append(notas, t.Passo+": "+t.Erro)
				continue
			}
			for _, v := range t.Verificacoes {
				if !v.Ok && rc.Status != nucleo.Bloqueado {
					rc.Status = nucleo.Falhou
				}
			}
		}
		ev, _ := json.MarshalIndent(struct {
			Spec   string  `json:"spec"`
			Trocas []Troca `json:"trocas"`
		}{sp.Nome, rc.Trocas}, "", "  ")
		ev = mascarar(ev, segredos)
		var dur int64
		for _, t := range rc.Trocas {
			dur += t.DuracaoMs
		}
		res, err := s.RegistrarExecucao(nucleo.NovaExecucao{
			CenarioID: cid, Status: rc.Status, Config: amb.Nome, Executor: "api", DuracaoMs: dur,
			Referencia: caminhoSpec + "@" + rc.Trocas[0].Em, Notas: strings.Join(notas, "; "),
			Gerados: []nucleo.ArquivoGerado{{Nome: strings.ToLower(cid) + "-http.json", Bytes: ev}},
		})
		if err != nil {
			return out, err
		}
		rc.Execucao = res.ID
		out = append(out, *rc)
	}
	return out, nil
}

func (r Runner) cenario(s *nucleo.Sessao, sp Spec, p Passo) (string, error) {
	if p.Cenario != "" {
		if c := s.Estado.Cenario(p.Cenario); c != nil {
			return c.ID, nil
		}
		if c := s.Estado.CenarioPorChave(p.Cenario); c != nil {
			return c.ID, nil
		}
		if strings.HasPrefix(strings.ToUpper(p.Cenario), "CEN-") {
			return "", fmt.Errorf("passo %q: cenário %s não existe", p.Nome, p.Cenario)
		}
	}
	chave := p.Cenario
	if chave == "" {
		chave = "api::" + sp.Nome + "::" + p.Nome
	}
	titulo := p.Cenario
	if titulo == "" {
		titulo = p.Nome
	}
	res, err := s.AdicionarCenario(nucleo.Cenario{Titulo: titulo, Camada: "api", Tipo: "funcional", Chave: chave, Automatizado: true})
	return res.ID, err
}

func metodo(p Passo) string {
	if p.Metodo == "" {
		return "GET"
	}
	return strings.ToUpper(p.Metodo)
}

var marcador = regexp.MustCompile(`\{\{\s*([\w.]+)\s*\}\}`)

func (r Runner) interpolar(s string, vars map[string]string, segredos map[string]bool) string {
	return marcador.ReplaceAllStringFunc(s, func(m string) string {
		k := marcador.FindStringSubmatch(m)[1]
		if strings.HasPrefix(k, "env.") {
			v := r.Env(k[4:])
			if len(v) >= 4 {
				segredos[v] = true // valores vindos do ambiente nunca vão para a evidência
			}
			return v
		}
		if v, ok := vars[k]; ok {
			return v
		}
		return m
	})
}

func (r Runner) trocar(base string, sp Spec, p Passo, vars map[string]string, segredos map[string]bool) (Troca, any) {
	t := Troca{Passo: p.Nome, Metodo: metodo(p), Em: time.Now().UTC().Format(time.RFC3339Nano), CabecalhosReq: map[string]string{}}
	t.URL = strings.TrimRight(base, "/") + "/" + strings.TrimLeft(r.interpolar(p.Caminho, vars, segredos), "/")
	var corpo io.Reader
	if p.JSON != nil {
		j, _ := json.Marshal(p.JSON)
		t.CorpoReq = r.interpolar(string(j), vars, segredos)
		corpo = strings.NewReader(t.CorpoReq)
		t.CabecalhosReq["Content-Type"] = "application/json"
	} else if p.Corpo != "" {
		t.CorpoReq = r.interpolar(p.Corpo, vars, segredos)
		corpo = strings.NewReader(t.CorpoReq)
	}
	for _, h := range []map[string]string{sp.Cabecalhos, p.Cabecalhos} {
		for k, v := range h {
			t.CabecalhosReq[k] = r.interpolar(v, vars, segredos)
		}
	}
	// a URL final também é conferida (um {{var}} pode ter mudado o host)
	if _, err := r.Cfg.AutorizarURL(t.URL); err != nil {
		t.Erro = err.Error()
		return t, nil
	}
	req, err := http.NewRequest(t.Metodo, t.URL, corpo)
	if err != nil {
		t.Erro = err.Error()
		return t, nil
	}
	for k, v := range t.CabecalhosReq {
		req.Header.Set(k, v)
	}
	limite := time.Duration(p.TempoLimiteMs) * time.Millisecond
	if limite == 0 {
		limite = 15 * time.Second
	}
	cli := *r.Cliente
	cli.Timeout = limite
	ini := time.Now()
	res, err := cli.Do(req)
	t.DuracaoMs = time.Since(ini).Milliseconds()
	for k := range t.CabecalhosReq {
		if sensivel.MatchString(k) {
			t.CabecalhosReq[k] = "***"
		}
	}
	if err != nil {
		t.Erro = err.Error()
		return t, nil
	}
	defer res.Body.Close()
	bruto, _ := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	t.Status = res.StatusCode
	t.CorpoRes = string(bruto)
	t.CabecalhosRes = map[string]string{}
	for k := range res.Header {
		v := res.Header.Get(k)
		if sensivel.MatchString(k) {
			v = "***"
		}
		t.CabecalhosRes[k] = v
	}
	var doc any
	_ = json.Unmarshal(bruto, &doc)
	t.Verificacoes = verificar(p.Espera, res, t, doc)
	return t, doc
}

func verificar(e Espera, res *http.Response, t Troca, doc any) []Verificacao {
	var v []Verificacao
	add := func(nome string, ok bool, esp, obt any) { v = append(v, Verificacao{nome, ok, esp, obt}) }
	if e.Status != 0 {
		add("status", res.StatusCode == e.Status, e.Status, res.StatusCode)
	}
	if len(e.StatusEm) > 0 {
		ok := false
		for _, s := range e.StatusEm {
			ok = ok || s == res.StatusCode
		}
		add("status em", ok, e.StatusEm, res.StatusCode)
	}
	if e.Status == 0 && len(e.StatusEm) == 0 {
		add("status 2xx", res.StatusCode >= 200 && res.StatusCode < 300, "2xx", res.StatusCode)
	}
	if e.TempoMaxMs > 0 {
		add("tempo máximo (ms)", t.DuracaoMs <= e.TempoMaxMs, e.TempoMaxMs, t.DuracaoMs)
	}
	for expr, esp := range e.JSON {
		obt, ok := Caminho(doc, expr)
		add(expr, ok && iguais(esp, obt), esp, obt)
	}
	for _, expr := range e.Existe {
		_, ok := Caminho(doc, expr)
		add(expr+" existe", ok, true, ok)
	}
	for _, expr := range e.Ausente {
		obt, ok := Caminho(doc, expr)
		add(expr+" ausente", !ok, nil, obt)
	}
	for expr, tipo := range e.Tipo {
		obt, ok := Caminho(doc, expr)
		add(expr+" tipo", ok && tipoDe(obt) == tipo, tipo, tipoDe(obt))
	}
	for k, esp := range e.Cabecalho {
		obt := res.Header.Get(k)
		ok := obt == esp
		if strings.HasPrefix(esp, "~") {
			ok = strings.Contains(strings.ToLower(obt), strings.ToLower(esp[1:]))
		}
		add("cabeçalho "+k, ok, esp, obt)
	}
	for _, s := range e.Contem {
		add("contém "+strconv.Quote(s), strings.Contains(t.CorpoRes, s), s, nil)
	}
	for _, s := range e.NaoContem {
		add("não contém "+strconv.Quote(s), !strings.Contains(t.CorpoRes, s), s, nil)
	}
	if e.Regex != "" {
		re, err := regexp.Compile(e.Regex)
		add("regex", err == nil && re.MatchString(t.CorpoRes), e.Regex, nil)
	}
	return v
}

func iguais(a, b any) bool {
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return bytes.Equal(ja, jb)
}

func tipoDe(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case string:
		return "string"
	case float64:
		return "number"
	case bool:
		return "boolean"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	}
	return "?"
}

func mascarar(b []byte, segredos map[string]bool) []byte {
	for s := range segredos {
		b = bytes.ReplaceAll(b, []byte(s), []byte("***"))
		if j, err := json.Marshal(s); err == nil { // forma escapada dentro de strings JSON
			b = bytes.ReplaceAll(b, j[1:len(j)-1], []byte("***"))
		}
	}
	return b
}
