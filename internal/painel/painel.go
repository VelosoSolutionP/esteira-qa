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
	"io/fs"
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
	Fab   *Fabrica       // opcional: criar esteira, proteger branches e BI (exige token do GitHub)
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
	m.HandleFunc("GET /saude", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	m.HandleFunc("GET /api/projetos", s.autenticado(s.listarProjetos))
	m.HandleFunc("GET /api/projetos/{p}/rodadas", s.autenticado(s.listarRodadas))
	m.HandleFunc("GET /api/projetos/{p}/rodadas/{id}", s.autenticado(s.detalhar))
	m.HandleFunc("GET /api/projetos/{p}/evidencias/{xx}/{arq}", s.autenticado(s.evidencia))
	m.HandleFunc("POST /api/projetos/{p}/rodadas", s.receber)
	if s.Fab != nil {
		s.Fab.rotas(m, s)
	}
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
	_ = json.NewEncoder(w).Encode(v) // cliente que desconecta no meio não tem a quem avisar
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
	// #nosec G304 -- id já validado por nomeRodada; pasta vem da configuração do servidor
	if b, err := os.ReadFile(filepath.Join(pasta, "rodadas", id, "portao.json")); err == nil {
		_ = json.Unmarshal(b, &p) // política ilegível: fica a do servidor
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
	http.ServeFile(w, r, filepath.Join(pasta, "evidencias", xx, arq))       // xx e arq validados por regex acima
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
	if err := os.MkdirAll(s.Dados, 0o750); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	tmp, err := os.MkdirTemp(s.Dados, ".recebendo-")
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	defer func() { _ = os.RemoveAll(tmp) }()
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
		_ = json.NewEncoder(w).Encode(map[string]any{"erro": "rodada não passou na auditoria", "auditoria": d.Auditoria})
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
	_ = json.NewEncoder(w).Encode(resumir(d))
}

// limites do pacote recebido, contra "bomba" de descompressão
const (
	limiteArquivo  = 256 << 20
	limiteTotal    = 2 << 30
	limiteEntradas = 100000
)

// extrair grava o pacote dentro de dst via os.Root: nenhum caminho sai da pasta, nem por link simbólico.
func extrair(r io.Reader, dst string) (string, error) {
	raiz, err := os.OpenRoot(dst)
	if err != nil {
		return "", err
	}
	defer raiz.Close()
	gz, err := gzip.NewReader(r)
	if err != nil {
		return "", errors.New("corpo não é tar.gz")
	}
	tr := tar.NewReader(gz)
	id := ""
	var total int64
	for n := 0; ; n++ {
		if n > limiteEntradas {
			return "", errors.New("pacote com entradas demais")
		}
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
		if h.Size > limiteArquivo || total+h.Size > limiteTotal {
			return "", errors.New("pacote grande demais")
		}
		total += h.Size
		if m[2] != "" {
			if id != "" && id != m[2] {
				return "", errors.New("pacote com mais de uma rodada")
			}
			id = m[2]
		}
		if err := raiz.MkdirAll(filepath.Dir(filepath.FromSlash(h.Name)), 0o750); err != nil {
			return "", err
		}
		f, err := raiz.OpenFile(filepath.FromSlash(h.Name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return "", err
		}
		// h.Size já foi limitado acima; LimitReader garante que o conteúdo não passa do declarado
		_, err = io.Copy(f, io.LimitReader(tr, h.Size))
		if errFechar := f.Close(); err == nil {
			err = errFechar
		}
		if err != nil {
			return "", err
		}
	}
	if id == "" {
		return "", errors.New("pacote sem rodadas/<id>/eventos.jsonl")
	}
	return id, nil
}

// incorporar move o que foi conferido para o projeto. Os nomes já passaram pelo filtro de extrair;
// mesmo assim, origem e destino são abertos como os.Root.
func incorporar(tmp, destino, id string) error {
	if err := os.MkdirAll(destino, 0o750); err != nil { // #nosec G703 -- projeto validado por nomeProjeto
		return err
	}
	org, err := os.OpenRoot(tmp)
	if err != nil {
		return err
	}
	defer org.Close()
	dst, err := os.OpenRoot(destino)
	if err != nil {
		return err
	}
	defer dst.Close()
	var nomes []string
	err = fs.WalkDir(org.FS(), "evidencias", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if !d.IsDir() {
			nomes = append(nomes, p)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, p := range nomes {
		if _, err := dst.Stat(p); err == nil {
			continue // mesmo hash, mesmo conteúdo
		}
		if err := copiar(org, dst, p); err != nil {
			return err
		}
	}
	alvo := filepath.Join("rodadas", id)
	if err := dst.MkdirAll(alvo, 0o750); err != nil {
		return err
	}
	for _, nome := range []string{"eventos.jsonl", "portao.json"} {
		p := filepath.Join(alvo, nome)
		if _, err := org.Stat(p); err != nil {
			continue
		}
		if err := dst.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := copiar(org, dst, p); err != nil {
			return err
		}
	}
	return nil
}

func copiar(org, dst *os.Root, p string) error {
	if err := dst.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return err
	}
	in, err := org.Open(p)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := dst.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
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
	b, err := os.ReadFile(s.Livro.Caminho) // #nosec G304 -- livro da própria rodada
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
			b, err := os.ReadFile(filepath.Join(s.Pasta, filepath.FromSlash(ev.Caminho))) // #nosec G304 -- caminho do cofre gerado pelo próprio eqa
			if err != nil {
				return err
			}
			if err := add(ev.Caminho, b); err != nil {
				return err
			}
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	req, err := http.NewRequest("POST", strings.TrimRight(url, "/")+"/api/projetos/"+projeto+"/rodadas", &buf)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/gzip")
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := (&http.Client{Timeout: 5 * time.Minute}).Do(req) // #nosec G704 -- URL do painel é configuração de quem roda a CLI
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
