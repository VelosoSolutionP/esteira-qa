package importar

import (
	"bufio"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/VelosoSolutionP/esteira-qa/internal/nucleo"
)

// ---------- JUnit XML (Maven, pytest, Jest, Playwright, Maestro, gotestsum, dotnet JunitXml.TestLogger) ----------

type junitCaso struct {
	Nome   string  `xml:"name,attr"`
	Classe string  `xml:"classname,attr"`
	Tempo  string  `xml:"time,attr"`
	Falha  *junitM `xml:"failure"`
	Erro   *junitM `xml:"error"`
	Pulado *junitM `xml:"skipped"`
	SysOut string  `xml:"system-out"`
	SysErr string  `xml:"system-err"`
}
type junitM struct {
	Mensagem string `xml:"message,attr"`
	Texto    string `xml:",chardata"`
}
type junitSuite struct {
	Nome   string       `xml:"name,attr"`
	Casos  []junitCaso  `xml:"testcase"`
	Suites []junitSuite `xml:"testsuite"`
}

var anexoJUnit = regexp.MustCompile(`\[\[ATTACHMENT\|([^\]]+)\]\]`)

func LerJUnit(b []byte, dir string) ([]Caso, error) {
	var raiz struct {
		XMLName xml.Name
		junitSuite
	}
	if err := xml.Unmarshal(b, &raiz); err != nil {
		return nil, fmt.Errorf("JUnit inválido: %w", err)
	}
	var out []Caso
	var andar func(s junitSuite)
	andar = func(s junitSuite) {
		for _, c := range s.Casos {
			k := Caso{Classe: c.Classe, Nome: c.Nome, Status: nucleo.Passou, Saida: limitar(c.SysOut + c.SysErr)}
			if k.Classe == "" {
				k.Classe = s.Nome
			}
			if f, err := strconv.ParseFloat(c.Tempo, 64); err == nil {
				k.DuracaoMs = int64(f * 1000)
			}
			switch {
			case c.Falha != nil:
				k.Status, k.Mensagem = nucleo.Falhou, primeiro(c.Falha.Mensagem, c.Falha.Texto)
			case c.Erro != nil:
				k.Status, k.Mensagem = nucleo.Falhou, primeiro(c.Erro.Mensagem, c.Erro.Texto)
			case c.Pulado != nil:
				k.Status, k.Mensagem = nucleo.Pulado, primeiro(c.Pulado.Mensagem, c.Pulado.Texto)
			}
			for _, m := range anexoJUnit.FindAllStringSubmatch(c.SysOut, -1) {
				k.Anexos = append(k.Anexos, absoluto(dir, m[1]))
			}
			out = append(out, k)
		}
		for _, f := range s.Suites {
			andar(f)
		}
	}
	andar(raiz.junitSuite)
	return out, nil
}

// ---------- TRX (dotnet test --logger trx) ----------

type trx struct {
	Config struct {
		Deploy struct {
			Raiz string `xml:"runDeploymentRoot,attr"`
		} `xml:"Deployment"`
	} `xml:"TestSettings"`
	Definicoes []struct {
		ID     string `xml:"id,attr"`
		Nome   string `xml:"name,attr"`
		Metodo struct {
			Classe string `xml:"className,attr"`
			Nome   string `xml:"name,attr"`
		} `xml:"TestMethod"`
	} `xml:"TestDefinitions>UnitTest"`
	Resultados []struct {
		TesteID   string `xml:"testId,attr"`
		Nome      string `xml:"testName,attr"`
		Resultado string `xml:"outcome,attr"`
		Duracao   string `xml:"duration,attr"`
		Saida     struct {
			StdOut   string `xml:"StdOut"`
			Mensagem string `xml:"ErrorInfo>Message"`
			Pilha    string `xml:"ErrorInfo>StackTrace"`
		} `xml:"Output"`
		Arquivos []struct {
			Caminho string `xml:"path,attr"`
		} `xml:"ResultFiles>ResultFile"`
		Execucao string `xml:"executionId,attr"`
	} `xml:"Results>UnitTestResult"`
}

func LerTRX(b []byte, dir string) ([]Caso, error) {
	var t trx
	if err := xml.Unmarshal(b, &t); err != nil {
		return nil, fmt.Errorf("TRX inválido: %w", err)
	}
	classe := map[string]string{}
	for _, d := range t.Definicoes {
		classe[d.ID] = d.Metodo.Classe
	}
	var out []Caso
	for _, r := range t.Resultados {
		k := Caso{Classe: classe[r.TesteID], Nome: r.Nome, Saida: limitar(r.Saida.StdOut),
			Mensagem: strings.TrimSpace(r.Saida.Mensagem + "\n" + r.Saida.Pilha)}
		switch strings.ToLower(r.Resultado) {
		case "passed", "passedbutrunaborted":
			k.Status = nucleo.Passou
		case "failed", "error", "timeout":
			k.Status = nucleo.Falhou
		case "notexecuted", "notrunnable", "disconnected":
			k.Status = nucleo.Pulado
		default: // inconclusive, aborted, pending...
			k.Status = nucleo.Bloqueado
			if k.Mensagem == "" {
				k.Mensagem = "resultado " + r.Resultado + " no TRX"
			}
		}
		if d, err := duracaoTRX(r.Duracao); err == nil {
			k.DuracaoMs = d.Milliseconds()
		}
		for _, a := range r.Arquivos {
			// dotnet grava anexos em <dir do trx>/<nome do trx sem extensão>/In/<executionId>/
			k.Anexos = append(k.Anexos, absoluto(dir, a.Caminho))
			if t.Config.Deploy.Raiz != "" {
				k.Anexos = append(k.Anexos, filepath.Join(dir, t.Config.Deploy.Raiz, "In", r.Execucao, a.Caminho))
			}
		}
		out = append(out, k)
	}
	return out, nil
}

func duracaoTRX(s string) (time.Duration, error) {
	var h, m int
	var sec float64
	if _, err := fmt.Sscanf(s, "%d:%d:%f", &h, &m, &sec); err != nil {
		return 0, err
	}
	return time.Duration(h)*time.Hour + time.Duration(m)*time.Minute + time.Duration(sec*float64(time.Second)), nil
}

// ---------- go test -json ----------

func LerGoTest(b []byte, _ string) ([]Caso, error) {
	type ev struct {
		Action  string
		Package string
		Test    string
		Elapsed float64
		Output  string
	}
	casos := map[string]*Caso{}
	var ordem []string
	saidas := map[string]*strings.Builder{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		var e ev
		if json.Unmarshal(sc.Bytes(), &e) != nil || e.Test == "" {
			continue
		}
		k := e.Package + "::" + e.Test
		if saidas[k] == nil {
			saidas[k] = &strings.Builder{}
		}
		switch e.Action {
		case "output":
			_, _ = saidas[k].WriteString(e.Output) // strings.Builder não falha
		case "pass", "fail", "skip":
			st := map[string]nucleo.Status{"pass": nucleo.Passou, "fail": nucleo.Falhou, "skip": nucleo.Pulado}[e.Action]
			if _, ok := casos[k]; !ok {
				ordem = append(ordem, k)
			}
			casos[k] = &Caso{Classe: e.Package, Nome: e.Test, Status: st, DuracaoMs: int64(e.Elapsed * 1000)}
		}
	}
	var out []Caso
	for _, k := range ordem {
		c := *casos[k]
		c.Saida = limitar(saidas[k].String())
		if c.Status != nucleo.Passou {
			c.Mensagem = ultimasLinhas(c.Saida, 8)
		}
		out = append(out, c)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("nenhum teste no go test -json")
	}
	return out, nil
}

// ---------- Playwright --reporter=json ----------

type pwSuite struct {
	Titulo string    `json:"title"`
	Arq    string    `json:"file"`
	Specs  []pwSpec  `json:"specs"`
	Suites []pwSuite `json:"suites"`
}
type pwSpec struct {
	Titulo string `json:"title"`
	Testes []struct {
		Projeto    string `json:"projectName"`
		Status     string `json:"status"` // expected, unexpected, flaky, skipped
		Resultados []struct {
			Status  string `json:"status"`
			Duracao int64  `json:"duration"`
			Erro    *struct {
				Mensagem string `json:"message"`
			} `json:"error"`
			Anexos []struct {
				Caminho string `json:"path"`
			} `json:"attachments"`
		} `json:"results"`
		Anotacoes []struct {
			Tipo string `json:"type"`
			Desc string `json:"description"`
		} `json:"annotations"`
	} `json:"tests"`
}

var ansi = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func LerPlaywright(b []byte, dir string) ([]Caso, error) {
	var r struct {
		Suites []pwSuite `json:"suites"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("JSON do Playwright inválido: %w", err)
	}
	var out []Caso
	var andar func(s pwSuite, caminho []string, arq string)
	andar = func(s pwSuite, caminho []string, arq string) {
		if s.Arq != "" {
			arq = s.Arq
		}
		if s.Titulo != "" && s.Titulo != arq {
			caminho = append(caminho, s.Titulo)
		}
		for _, sp := range s.Specs {
			for _, t := range sp.Testes {
				k := Caso{Classe: arq, Nome: strings.Join(append(append([]string{}, caminho...), sp.Titulo), " › "), Config: t.Projeto}
				switch t.Status {
				case "expected":
					k.Status = nucleo.Passou
				case "flaky":
					k.Status, k.Instavel = nucleo.Passou, true
				case "skipped":
					k.Status = nucleo.Pulado
					for _, a := range t.Anotacoes {
						if a.Tipo == "skip" || a.Tipo == "fixme" {
							k.Mensagem = a.Desc
						}
					}
				default:
					k.Status = nucleo.Falhou
				}
				if n := len(t.Resultados); n > 0 {
					ult := t.Resultados[n-1]
					k.DuracaoMs = ult.Duracao
					if ult.Erro != nil {
						k.Mensagem = ansi.ReplaceAllString(ult.Erro.Mensagem, "")
					}
					for _, a := range ult.Anexos {
						if a.Caminho != "" {
							k.Anexos = append(k.Anexos, absoluto(dir, a.Caminho))
						}
					}
				}
				out = append(out, k)
			}
		}
		for _, f := range s.Suites {
			andar(f, caminho, arq)
		}
	}
	for _, s := range r.Suites {
		andar(s, nil, "")
	}
	return out, nil
}

// ---------- utilitários ----------

func primeiro(xs ...string) string {
	for _, x := range xs {
		if x = strings.TrimSpace(x); x != "" {
			return x
		}
	}
	return ""
}

func limitar(s string) string {
	const max = 16 << 10
	if len(s) > max {
		return s[:max] + "\n…(cortado)"
	}
	return s
}

func ultimasLinhas(s string, n int) string {
	l := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(l) > n {
		l = l[len(l)-n:]
	}
	return strings.Join(l, "\n")
}

func absoluto(dir, p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(dir, p)
}
