// Package painel serve a API (somente leitura, mais o recebimento de rodadas) usada pelo front
// Next.js, e envia rodadas da CI para um painel central. O servidor nunca confia no que recebe:
// recalcula tudo e confere corrente e hashes antes de aceitar.
package painel

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/VelosoSolutionP/esteira-qa/internal/config"
	"github.com/VelosoSolutionP/esteira-qa/internal/nucleo"
	"github.com/VelosoSolutionP/esteira-qa/internal/portao"
)

const limiteEnvio = 512 << 20

var (
	nomeProjeto = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,79}$`)
	nomeRodada  = regexp.MustCompile(`^[0-9]{8}-[0-9]{6}-[a-z0-9-]{1,40}$`)
	entradaTar  = regexp.MustCompile(`^(rodadas/([0-9]{8}-[0-9]{6}-[a-z0-9-]{1,40})/(eventos\.jsonl|portao\.json)|evidencias/[0-9a-f]{2}/[0-9a-f]{64}(\.[a-z0-9]{1,10})?)$`)
	arquivoEvid = regexp.MustCompile(`^[0-9a-f]{64}(\.[a-z0-9]{1,10})?$`)
)

type Servidor struct {
	Dados string         // pasta central: <Dados>/<projeto>/{rodadas,evidencias}
	Local *config.Config // sem Dados: serve só a .qa do diretório atual
	Token string         // se vazio: leitura aberta e recebimento desligado
}

func (s Servidor) projetos() map[string]string {
	out := map[string]string{}
	if s.Dados == "" {
		out[s.Local.Projeto] = s.Local.PastaEstado
		return out
	}
	ents, _ := os.ReadDir(s.Dados)
	for _, e := range ents {
		if e.IsDir() && nomeProjeto.MatchString(e.Name()) {
			out[e.Name()] = filepath.Join(s.Dados, e.Name())
		}
	}
	return out
}

func (s Servidor) Rotas() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /saude", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	m.HandleFunc("GET /api/projetos", s.autenticado(s.listarProjetos))
	m.HandleFunc("GET /api/projetos/{p}/rodadas", s.autenticado(s.listarRodadas))
	m.HandleFunc("GET /api/projetos/{p}/rodadas/{id}", s.autenticado(s.detalhar))
	m.HandleFunc("GET /api/projetos/{p}/evidencias/{xx}/{arq}", s.autenticado(s.evidencia))
	m.HandleFunc("POST /api/projetos/{p}/rodadas", s.receber)
	return cabecalhos(m)
}

func (s Servidor) Escutar(end string) error {
	log.Printf("eqa servir em %s (projetos: %d)", end, len(s.projetos()))
	srv := &http.Server{Addr: end, Handler: s.Rotas(), ReadHeaderTimeout: 10 * time.Second}
	return srv.ListenAndServe()
}

func cabecalhos(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		h.ServeHTTP(w, r)
	})
}

func (s Servidor) tokenOk(r *http.Request) bool {
	t := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	return subtle.ConstantTimeCompare([]byte(t), []byte(s.Token)) == 1
}

func (s Servidor) autenticado(f http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.Token != "" && !s.tokenOk(r) {
			http.Error(w, "token inválido", http.StatusUnauthorized)
			return
		}
		f(w, r)
	}
}

func responder(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

type Resumo struct {
	ID              string                `json:"id"`
	Titulo          string                `json:"titulo"`
	Branch          string                `json:"branch,omitempty"`
	Commit          string                `json:"commit,omitempty"`
	CriadaEm        string                `json:"criadaEm"`
	Veredito        string                `json:"veredito"`
	Aprovado        bool                  `json:"aprovado"`
	Integra         bool                  `json:"integra"`
	PorStatus       map[nucleo.Status]int `json:"porStatus"`
	TaxaAprovacao   *float64              `json:"taxaAprovacao"`
	Cobertura       *float64              `json:"cobertura"`
	DefeitosAbertos map[string]int        `json:"defeitosAbertos"`
	Cenarios        int                   `json:"cenarios"`
	Cabeca          string                `json:"cabeca"`
}

type Detalhe struct {
	Estado    *nucleo.Estado    `json:"estado"`
	Decisao   portao.Decisao    `json:"decisao"`
	Auditoria []nucleo.Problema `json:"auditoria"`
}

func (s Servidor) politica(pasta, id string) config.Portao {
	p := s.Local.Portao
	if b, err := os.ReadFile(filepath.Join(pasta, "rodadas", id, "portao.json")); err == nil {
		json.Unmarshal(b, &p)
	}
	return p
}

func (s Servidor) carregar(pasta, id string) (*nucleo.Sessao, Detalhe, error) {
	ss, err := nucleo.Abrir(pasta, id)
	if err != nil {
		return nil, Detalhe{}, err
	}
	aud := ss.Auditar("")
	if aud == nil {
		aud = []nucleo.Problema{}
	}
	return ss, Detalhe{Estado: ss.Estado, Decisao: portao.Avaliar(s.politica(pasta, id), ss.Estado, aud), Auditoria: aud}, nil
}

func resumir(d Detalhe) Resumo {
	m := d.Decisao.Metricas
	return Resumo{ID: m.Rodada.ID, Titulo: m.Rodada.Titulo, Branch: m.Rodada.Branch, Commit: m.Rodada.Commit, CriadaEm: m.Rodada.CriadaEm,
		Veredito: m.Veredito, Aprovado: d.Decisao.Aprovado, Integra: len(d.Auditoria) == 0, PorStatus: m.PorStatus,
		TaxaAprovacao: m.TaxaAprovacao, Cobertura: m.Cobertura, DefeitosAbertos: m.DefeitosAbertos, Cenarios: m.Totais.Cenarios, Cabeca: m.Cabeca}
}

func (s Servidor) listarProjetos(w http.ResponseWriter, _ *http.Request) {
	type proj struct {
		Nome    string  `json:"nome"`
		Rodadas int     `json:"rodadas"`
		Ultima  *Resumo `json:"ultima,omitempty"`
	}
	out := []proj{}
	for nome, pasta := range s.projetos() {
		ids := nucleo.ListarRodadas(pasta)
		p := proj{Nome: nome, Rodadas: len(ids)}
		if len(ids) > 0 {
			if _, d, err := s.carregar(pasta, ids[0]); err == nil {
				r := resumir(d)
				p.Ultima = &r
			}
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Nome < out[j].Nome })
	responder(w, out)
}

func (s Servidor) pasta(w http.ResponseWriter, r *http.Request) (string, bool) {
	p, ok := s.projetos()[r.PathValue("p")]
	if !ok {
		http.Error(w, "projeto não encontrado", http.StatusNotFound)
	}
	return p, ok
}

func (s Servidor) listarRodadas(w http.ResponseWriter, r *http.Request) {
	pasta, ok := s.pasta(w, r)
	if !ok {
		return
	}
	out := []Resumo{}
	for i, id := range nucleo.ListarRodadas(pasta) {
		if i == 200 {
			break
		}
		if _, d, err := s.carregar(pasta, id); err == nil {
			out = append(out, resumir(d))
		}
	}
	responder(w, out)
}

func (s Servidor) detalhar(w http.ResponseWriter, r *http.Request) {
	pasta, ok := s.pasta(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if !nomeRodada.MatchString(id) {
		http.Error(w, "rodada inválida", http.StatusBadRequest)
		return
	}
	_, d, err := s.carregar(pasta, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	responder(w, d)
}

func (s Servidor) evidencia(w http.ResponseWriter, r *http.Request) {
	pasta, ok := s.pasta(w, r)
	if !ok {
		return
	}
	xx, arq := r.PathValue("xx"), r.PathValue("arq")
	if !arquivoEvid.MatchString(arq) || arq[:2] != xx {
		http.Error(w, "evidência inválida", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; style-src 'unsafe-inline'; sandbox")
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable") // endereçada por conteúdo
	http.ServeFile(w, r, filepath.Join(pasta, "evidencias", xx, arq))
}

// receber aceita um tar.gz (rodadas/<id>/eventos.jsonl, portao.json, evidencias/...), confere tudo
// numa pasta temporária e só então incorpora ao projeto.
func (s Servidor) receber(w http.ResponseWriter, r *http.Request) {
	if s.Token == "" || s.Dados == "" {
		http.Error(w, "recebimento desligado: inicie com --dados e EQA_TOKEN", http.StatusForbidden)
		return
	}
	if !s.tokenOk(r) {
		http.Error(w, "token inválido", http.StatusUnauthorized)
		return
	}
	proj := r.PathValue("p")
	if !nomeProjeto.MatchString(proj) {
		http.Error(w, "nome de projeto inválido", http.StatusBadRequest)
		return
	}
	os.MkdirAll(s.Dados, 0o755)
	tmp, err := os.MkdirTemp(s.Dados, ".recebendo-")
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	defer os.RemoveAll(tmp)
	id, err := extrair(http.MaxBytesReader(w, r.Body, limiteEnvio), tmp)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	novo, d, err := s.carregar(tmp, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if len(d.Auditoria) > 0 {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusUnprocessableEntity)
		json.NewEncoder(w).Encode(map[string]any{"erro": "rodada não passou na auditoria", "auditoria": d.Auditoria})
		return
	}
	destino := filepath.Join(s.Dados, proj)
	// rodada já recebida: só aceita se a nova continuar a antiga (registro só de acréscimo)
	if antiga, err := nucleo.Abrir(destino, id); err == nil {
		ev := antiga.Livro.Eventos
		if len(ev) > len(novo.Livro.Eventos) || (len(ev) > 0 && novo.Livro.Eventos[len(ev)-1].Hash != ev[len(ev)-1].Hash) {
			http.Error(w, "rodada já existe com outro histórico", http.StatusConflict)
			return
		}
	}
	if err := incorporar(tmp, destino, id); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(resumir(d))
}

func extrair(r io.Reader, dst string) (string, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return "", errors.New("corpo não é tar.gz")
	}
	tr := tar.NewReader(gz)
	id := ""
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		m := entradaTar.FindStringSubmatch(h.Name)
		if m == nil {
			return "", fmt.Errorf("entrada não permitida no pacote: %q", h.Name)
		}
		if m[2] != "" {
			if id != "" && id != m[2] {
				return "", errors.New("pacote com mais de uma rodada")
			}
			id = m[2]
		}
		p := filepath.Join(dst, filepath.FromSlash(h.Name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			return "", err
		}
		_, err = io.Copy(f, tr)
		f.Close()
		if err != nil {
			return "", err
		}
	}
	if id == "" {
		return "", errors.New("pacote sem rodadas/<id>/eventos.jsonl")
	}
	return id, nil
}

func incorporar(tmp, destino, id string) error {
	err := filepath.WalkDir(filepath.Join(tmp, "evidencias"), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(tmp, p)
		alvo := filepath.Join(destino, rel)
		if _, err := os.Stat(alvo); err == nil {
			return nil // mesmo hash, mesmo conteúdo
		}
		os.MkdirAll(filepath.Dir(alvo), 0o755)
		return os.Rename(p, alvo)
	})
	if err != nil {
		return err
	}
	alvo := filepath.Join(destino, "rodadas", id)
	os.MkdirAll(filepath.Dir(alvo), 0o755)
	os.RemoveAll(alvo)
	return os.Rename(filepath.Join(tmp, "rodadas", id), alvo)
}

// Enviar empacota a rodada com as evidências que ela referencia e manda ao painel.
func Enviar(s *nucleo.Sessao, projeto, url, token string, politica config.Portao) error {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	add := func(nome string, b []byte) error {
		if err := tw.WriteHeader(&tar.Header{Name: nome, Mode: 0o644, Size: int64(len(b)), ModTime: time.Now()}); err != nil {
			return err
		}
		_, err := tw.Write(b)
		return err
	}
	id := s.Estado.Rodada.ID
	b, err := os.ReadFile(s.Livro.Caminho)
	if err != nil {
		return err
	}
	if err := add("rodadas/"+id+"/eventos.jsonl", b); err != nil {
		return err
	}
	pj, _ := json.Marshal(politica)
	if err := add("rodadas/"+id+"/portao.json", pj); err != nil {
		return err
	}
	vistos := map[string]bool{}
	for _, x := range s.Estado.Execucoes {
		for _, ev := range x.Evidencias {
			if vistos[ev.Caminho] {
				continue
			}
			vistos[ev.Caminho] = true
			b, err := os.ReadFile(filepath.Join(s.Pasta, filepath.FromSlash(ev.Caminho)))
			if err != nil {
				return err
			}
			if err := add(ev.Caminho, b); err != nil {
				return err
			}
		}
	}
	tw.Close()
	gz.Close()
	req, err := http.NewRequest("POST", strings.TrimRight(url, "/")+"/api/projetos/"+projeto+"/rodadas", &buf)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/gzip")
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := (&http.Client{Timeout: 5 * time.Minute}).Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		return fmt.Errorf("painel recusou (%d): %s", res.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}
