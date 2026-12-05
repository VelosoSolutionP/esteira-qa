// Package gancho implementa os hooks do Claude Code (PreToolUse e Stop). É rede de proteção,
// não sandbox: as regras são por padrão de texto e um comando ofuscado pode passar.
package gancho

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/VelosoSolutionP/esteira-qa/internal/config"
	"github.com/VelosoSolutionP/esteira-qa/internal/nucleo"
)

type entrada struct {
	Ferramenta string          `json:"tool_name"`
	Dados      json.RawMessage `json:"tool_input"`
	StopAtivo  bool            `json:"stop_hook_active"`
	Cwd        string          `json:"cwd"`
}

type saidaPre struct {
	Hook struct {
		Evento  string `json:"hookEventName"`
		Decisao string `json:"permissionDecision"`
		Motivo  string `json:"permissionDecisionReason"`
	} `json:"hookSpecificOutput"`
}

var (
	escritaShell  = regexp.MustCompile(`(>>?|\btee\b|\brm\b|\bmv\b|\bcp\b|\bsed\s+-i|\btruncate\b|\bchmod\b|\bdd\b|\bperl\s+-[a-z]*i)`)
	leituraShell  = regexp.MustCompile(`\b(cat|less|more|head|tail|grep|base64|xxd|strings|source|\.)\s`)
	gitDestrutivo = regexp.MustCompile(`\bgit\s+(push\s+.*--force|push\s+-f|reset\s+--hard|clean\s+-[a-z]*f)`)
)

// PreFerramenta decide sobre uma chamada de ferramenta. Devolve "" quando não tem nada a dizer.
func PreFerramenta(cfg *config.Config, r io.Reader, w io.Writer) error {
	var e entrada
	if err := json.NewDecoder(r).Decode(&e); err != nil {
		return err
	}
	decisao, motivo := avaliar(cfg, e)
	if decisao == "" {
		return nil
	}
	var s saidaPre
	s.Hook.Evento, s.Hook.Decisao, s.Hook.Motivo = "PreToolUse", decisao, "Esteira QA: "+motivo
	return json.NewEncoder(w).Encode(s)
}

func avaliar(cfg *config.Config, e entrada) (string, string) {
	var d struct {
		Caminho  string `json:"file_path"`
		Notebook string `json:"notebook_path"`
		Comando  string `json:"command"`
		URL      string `json:"url"`
	}
	_ = json.Unmarshal(e.Dados, &d) // ferramenta sem esses campos: nada a conferir
	estado := strings.Trim(filepath.ToSlash(cfg.PastaEstado), "/") + "/"
	noEstado := func(p string) bool {
		p = filepath.ToSlash(p)
		return strings.HasPrefix(p, estado) || strings.Contains(p, "/"+estado)
	}
	switch e.Ferramenta {
	case "Edit", "Write", "MultiEdit", "NotebookEdit":
		p := d.Caminho + d.Notebook
		if noEstado(p) {
			return "deny", "o registro e as evidências só mudam pelo eqa (registro encadeado; edição manual quebra a auditoria)"
		}
		if cfg.Protegido(p) {
			return "deny", "arquivo de segredo ou sessão: use variáveis de ambiente"
		}
	case "Read":
		if cfg.Protegido(d.Caminho) {
			return "deny", "arquivo de segredo ou sessão: não é lido nem copiado para a conversa"
		}
	case "Bash":
		c := d.Comando
		if strings.Contains(c, estado) && escritaShell.MatchString(c) && !strings.HasPrefix(strings.TrimSpace(c), "eqa ") {
			return "deny", "não escreva em " + estado + " pelo shell; use os comandos do eqa"
		}
		for _, campo := range strings.Fields(c) {
			campo = strings.Trim(campo, `"'`)
			if cfg.Protegido(campo) && leituraShell.MatchString(c) {
				return "deny", "comando lê arquivo de segredo (" + campo + ")"
			}
		}
		if gitDestrutivo.MatchString(c) {
			return "ask", "operação git destrutiva: confirme"
		}
	case "WebFetch":
		if d.URL != "" {
			for _, b := range cfg.HostsBloqueados {
				if strings.Contains(d.URL, b) {
					return "deny", "host bloqueado no qa.ini: " + b
				}
			}
		}
	}
	return "", ""
}

// Parada impede encerrar a sessão com o registro ou as evidências corrompidos.
func Parada(cfg *config.Config, r io.Reader, w io.Writer) error {
	var e entrada
	_ = json.NewDecoder(r).Decode(&e) // entrada ilegível: trata como parada comum
	if e.StopAtivo {
		return nil
	}
	s, err := nucleo.Abrir(cfg.PastaEstado, "")
	if err != nil {
		return nil // sem rodada: nada a conferir
	}
	if p := s.Auditar(""); len(p) > 0 {
		var itens []string
		for _, x := range p {
			itens = append(itens, x.Mensagem)
		}
		return json.NewEncoder(w).Encode(map[string]string{
			"decision": "block",
			"reason":   fmt.Sprintf("Esteira QA: a rodada %s não passa na auditoria: %s. Corrija pelo eqa antes de encerrar.", s.Estado.Rodada.ID, strings.Join(itens, "; ")),
		})
	}
	return nil
}
