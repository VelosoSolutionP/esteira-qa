// Package importar transforma relatórios de runners (JUnit, TRX do dotnet test, go test -json,
// Playwright JSON) em execuções com evidência. Cada teste vira evidência própria (o trecho dele),
// mais o relatório original; reimportar o mesmo arquivo não duplica nada.
package importar

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/VelosoSolutionP/esteira-qa/internal/nucleo"
)

type Caso struct {
	Classe    string        `json:"classe,omitempty"`
	Nome      string        `json:"nome"`
	Status    nucleo.Status `json:"status"`
	DuracaoMs int64         `json:"duracaoMs"`
	Mensagem  string        `json:"mensagem,omitempty"`
	Saida     string        `json:"saida,omitempty"`
	Config    string        `json:"config,omitempty"`
	Instavel  bool          `json:"instavel,omitempty"`
	Anexos    []string      `json:"anexos,omitempty"`
}

type Leitor func(b []byte, dir string) ([]Caso, error)

var Leitores = map[string]Leitor{
	"junit":      LerJUnit,
	"trx":        LerTRX,
	"gotest":     LerGoTest,
	"playwright": LerPlaywright,
	"jest":       LerJest,
	"vitest":     LerJest,
	"rspec":      LerRSpec,
	"dart":       LerDart,
	"cargo":      LerCargo,
	"comando":    LerComando,
}

type Opcoes struct {
	Formato       string
	Config        string // força a configuração (ex.: linux-x64); senão a do próprio caso
	Camada        string // camada dos cenários criados automaticamente
	CriarCenarios bool   // testes sem cenário viram cenários de regressão
}

type Resumo struct {
	Casos      int      `json:"casos"`
	Novas      int      `json:"execucoesNovas"`
	Repetidas  int      `json:"execucoesRepetidas"`
	Criados    int      `json:"cenariosCriados"`
	SemCenario []string `json:"semCenario,omitempty"`
}

var refCenario = regexp.MustCompile(`\b(CEN-\d{3,})\b`)

func Importar(s *nucleo.Sessao, arquivo string, o Opcoes) (Resumo, error) {
	ler, ok := Leitores[o.Formato]
	if !ok {
		return Resumo{}, fmt.Errorf("formato %q desconhecido (junit, trx, gotest, playwright, jest, vitest, rspec, dart, cargo, comando)", o.Formato)
	}
	b, err := os.ReadFile(arquivo) // #nosec G304 -- caminho informado por quem roda a CLI
	if err != nil {
		return Resumo{}, err
	}
	casos, err := ler(b, filepath.Dir(arquivo))
	for i := range casos { // alguns runners escapam duas vezes (o XML já tira uma): &quot; vira "
		casos[i].Nome = desescapar(casos[i].Nome)
		casos[i].Classe = desescapar(casos[i].Classe)
	}
	if err != nil {
		return Resumo{}, fmt.Errorf("%s: %w", arquivo, err)
	}
	fonte, err := s.Cofre.GuardarBytes(filepath.Base(arquivo), b)
	if err != nil {
		return Resumo{}, err
	}
	r := Resumo{Casos: len(casos)}
	for _, c := range casos {
		// xUnit/NUnit gravam o nome totalmente qualificado: a chave fica Classe::Metodo nos dois formatos.
		if c.Classe != "" && strings.HasPrefix(c.Nome, c.Classe+".") {
			c.Nome = c.Nome[len(c.Classe)+1:]
		}
		cen, criado, err := acharCenario(s, c, o)
		if err != nil {
			return r, err
		}
		if cen == "" {
			r.SemCenario = append(r.SemCenario, rotulo(c))
			continue
		}
		if criado {
			r.Criados++
		}
		cfg := c.Config
		if o.Config != "" {
			cfg = o.Config
		}
		trecho, _ := json.MarshalIndent(struct {
			Fonte       string `json:"fonte"`
			FonteSHA256 string `json:"fonteSha256"`
			Formato     string `json:"formato"`
			Caso        Caso   `json:"caso"`
		}{filepath.Base(arquivo), fonte.SHA256, o.Formato, c}, "", "  ")
		nova := nucleo.NovaExecucao{
			CenarioID: cen, Status: c.Status, Config: cfg, Executor: o.Formato,
			Referencia: fonte.SHA256[:16] + ":" + idCaso(c), DuracaoMs: c.DuracaoMs, Instavel: c.Instavel,
			Gerados: []nucleo.ArquivoGerado{{Nome: nomeArquivo(c) + ".json", Bytes: trecho}, {Nome: filepath.Base(arquivo), Bytes: b}},
		}
		if c.Status == nucleo.Pulado || c.Status == nucleo.Bloqueado {
			nova.Notas = c.Mensagem
			if nova.Notas == "" {
				nova.Notas = "marcado como " + string(c.Status) + " pelo runner"
			}
		}
		for _, a := range c.Anexos {
			if _, err := os.Stat(a); err == nil {
				nova.Arquivos = append(nova.Arquivos, a)
			}
		}
		res, err := s.RegistrarExecucao(nova)
		if err != nil {
			return r, fmt.Errorf("%s: %w", rotulo(c), err)
		}
		if res.Criado {
			r.Novas++
		} else {
			r.Repetidas++
		}
	}
	return r, nil
}

// acharCenario: 1) "CEN-001" no nome do teste; 2) chave classe::nome; 3) cria, se permitido.
func acharCenario(s *nucleo.Sessao, c Caso, o Opcoes) (string, bool, error) {
	if m := refCenario.FindStringSubmatch(c.Classe + " " + c.Nome); m != nil {
		if cen := s.Estado.Cenario(m[1]); cen != nil {
			return cen.ID, false, nil
		}
	}
	chave := idCaso(c)
	if cen := s.Estado.CenarioPorChave(chave); cen != nil {
		return cen.ID, false, nil
	}
	if !o.CriarCenarios {
		return "", false, nil
	}
	camada := o.Camada
	if camada == "" {
		camada = "unidade"
		if o.Formato == "playwright" {
			camada = "web"
		}
	}
	res, err := s.AdicionarCenario(nucleo.Cenario{Titulo: rotulo(c), Tipo: "regressao", Camada: camada, Chave: chave, Automatizado: true})
	return res.ID, res.Criado, err
}

func idCaso(c Caso) string {
	if c.Classe == "" {
		return c.Nome
	}
	return c.Classe + "::" + c.Nome
}

func rotulo(c Caso) string {
	if c.Classe == "" {
		return c.Nome
	}
	i := strings.LastIndexAny(c.Classe, "./")
	return c.Classe[i+1:] + " › " + c.Nome
}

func nomeArquivo(c Caso) string {
	h := sha256.Sum256([]byte(idCaso(c) + "|" + c.Config))
	return "caso-" + hex.EncodeToString(h[:6])
}

func desescapar(s string) string {
	if !strings.Contains(s, "&") {
		return s
	}
	return html.UnescapeString(s)
}
