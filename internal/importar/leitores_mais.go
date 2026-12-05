package importar

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/VelosoSolutionP/esteira-qa/internal/nucleo"
)

// ---------- Jest / Vitest --json (mesmo formato) ----------

func LerJest(b []byte, _ string) ([]Caso, error) {
	var r struct {
		Resultados []struct {
			Arquivo string `json:"name"`
			Casos   []struct {
				Ancestrais []string `json:"ancestorTitles"`
				Titulo     string   `json:"title"`
				Status     string   `json:"status"`
				Duracao    *float64 `json:"duration"`
				Falhas     []string `json:"failureMessages"`
			} `json:"assertionResults"`
		} `json:"testResults"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("JSON do Jest/Vitest inválido: %w", err)
	}
	var out []Caso
	for _, f := range r.Resultados {
		classe := relativo(f.Arquivo)
		for _, c := range f.Casos {
			st := map[string]nucleo.Status{"passed": nucleo.Passou, "failed": nucleo.Falhou}[c.Status]
			if st == "" {
				st = nucleo.Pulado // pending, todo, skipped, disabled
			}
			k := Caso{Classe: classe, Nome: strings.Join(append(append([]string{}, c.Ancestrais...), c.Titulo), " › "), Status: st}
			if c.Duracao != nil {
				k.DuracaoMs = int64(*c.Duracao)
			}
			if len(c.Falhas) > 0 {
				k.Saida = limitar(ansi.ReplaceAllString(strings.Join(c.Falhas, "\n"), ""))
				k.Mensagem = ultimasLinhas(k.Saida, 8)
			}
			out = append(out, k)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("nenhum teste no JSON do Jest/Vitest")
	}
	return out, nil
}

// relativo tira o prefixo da máquina (/home/runner/work/x/x/, D:\a\x\x\) para Linux e Windows
// caírem no mesmo cenário.
var prefixoCI = regexp.MustCompile(`(?i)^.*?[\\/](work|a)[\\/][^\\/]+[\\/][^\\/]+[\\/]`)

func relativo(p string) string {
	return strings.ReplaceAll(prefixoCI.ReplaceAllString(p, ""), `\`, "/")
}

// ---------- RSpec --format json ----------

func LerRSpec(b []byte, _ string) ([]Caso, error) {
	var r struct {
		Exemplos []struct {
			Descricao string  `json:"full_description"`
			Status    string  `json:"status"`
			Arquivo   string  `json:"file_path"`
			Tempo     float64 `json:"run_time"`
			Excecao   *struct {
				Classe   string   `json:"class"`
				Mensagem string   `json:"message"`
				Pilha    []string `json:"backtrace"`
			} `json:"exception"`
			Pendente string `json:"pending_message"`
		} `json:"examples"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("JSON do RSpec inválido: %w", err)
	}
	var out []Caso
	for _, e := range r.Exemplos {
		st := map[string]nucleo.Status{"passed": nucleo.Passou, "failed": nucleo.Falhou}[e.Status]
		if st == "" {
			st = nucleo.Pulado
		}
		k := Caso{Classe: strings.TrimPrefix(e.Arquivo, "./"), Nome: e.Descricao, Status: st, DuracaoMs: int64(e.Tempo * 1000), Mensagem: e.Pendente}
		if e.Excecao != nil {
			k.Mensagem = e.Excecao.Classe + ": " + e.Excecao.Mensagem
			k.Saida = limitar(k.Mensagem + "\n" + strings.Join(e.Excecao.Pilha, "\n"))
		}
		out = append(out, k)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("nenhum exemplo no JSON do RSpec")
	}
	return out, nil
}

// ---------- dart test --reporter json / flutter test --machine ----------

func LerDart(b []byte, _ string) ([]Caso, error) {
	type ev struct {
		Tipo  string `json:"type"`
		Suite *struct {
			ID      int    `json:"id"`
			Caminho string `json:"path"`
		} `json:"suite"`
		Teste *struct {
			ID      int    `json:"id"`
			Nome    string `json:"name"`
			SuiteID int    `json:"suiteID"`
		} `json:"test"`
		TesteID   int    `json:"testID"`
		Resultado string `json:"result"`
		Pulado    bool   `json:"skipped"`
		Oculto    bool   `json:"hidden"`
		Tempo     int64  `json:"time"`
		Erro      string `json:"error"`
		Pilha     string `json:"stackTrace"`
		Mensagem  string `json:"message"`
	}
	suites := map[int]string{}
	type acum struct {
		caso   Caso
		inicio int64
		saida  strings.Builder
		fim    bool
	}
	testes := map[int]*acum{}
	var ordem []int
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		var e ev
		linha := bytes.TrimSpace(sc.Bytes())
		if len(linha) == 0 || linha[0] != '{' || json.Unmarshal(linha, &e) != nil {
			continue // flutter --machine mistura linhas que não são JSON
		}
		switch e.Tipo {
		case "suite":
			if e.Suite != nil {
				suites[e.Suite.ID] = relativo(e.Suite.Caminho)
			}
		case "testStart":
			if e.Teste != nil {
				testes[e.Teste.ID] = &acum{caso: Caso{Classe: suites[e.Teste.SuiteID], Nome: e.Teste.Nome}, inicio: e.Tempo}
				ordem = append(ordem, e.Teste.ID)
			}
		case "print", "error":
			if t := testes[e.TesteID]; t != nil {
				_, _ = t.saida.WriteString(e.Mensagem + e.Erro + "\n" + e.Pilha)
			}
		case "testDone":
			t := testes[e.TesteID]
			if t == nil {
				continue
			}
			if e.Oculto { // "loading arquivo.dart" e afins
				delete(testes, e.TesteID)
				continue
			}
			t.fim = true
			t.caso.DuracaoMs = e.Tempo - t.inicio
			switch {
			case e.Pulado:
				t.caso.Status = nucleo.Pulado
			case e.Resultado == "success":
				t.caso.Status = nucleo.Passou
			default:
				t.caso.Status = nucleo.Falhou
			}
		}
	}
	var out []Caso
	for _, id := range ordem {
		t := testes[id]
		if t == nil || !t.fim {
			continue
		}
		t.caso.Saida = limitar(t.saida.String())
		if t.caso.Status == nucleo.Falhou {
			t.caso.Mensagem = ultimasLinhas(t.caso.Saida, 8)
		}
		out = append(out, t.caso)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("nenhum teste no JSON do dart/flutter")
	}
	return out, nil
}

// ---------- cargo test (saída de texto do libtest) ----------

var (
	cargoRodando = regexp.MustCompile(`^\s*Running (?:unittests |tests? )?(\S+)`)
	cargoTeste   = regexp.MustCompile(`^test (\S+) \.\.\. (ok|FAILED|ignored)`)
	cargoSaida   = regexp.MustCompile(`^---- (\S+) stdout ----$`)
)

func LerCargo(b []byte, _ string) ([]Caso, error) {
	var out []Caso
	alvo := ""
	idx := map[string]int{}
	var atual string
	var saida strings.Builder
	fechar := func() {
		if i, ok := idx[atual]; ok && atual != "" {
			out[i].Saida = limitar(saida.String())
			out[i].Mensagem = ultimasLinhas(out[i].Saida, 8)
		}
		atual = ""
		saida.Reset()
	}
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		l := strings.TrimRight(sc.Text(), "\r")
		if m := cargoRodando.FindStringSubmatch(l); m != nil {
			fechar()
			alvo = strings.ReplaceAll(m[1], `\`, "/")
			continue
		}
		if m := cargoTeste.FindStringSubmatch(l); m != nil {
			st := map[string]nucleo.Status{"ok": nucleo.Passou, "FAILED": nucleo.Falhou, "ignored": nucleo.Pulado}[m[2]]
			idx[alvo+"::"+m[1]] = len(out)
			out = append(out, Caso{Classe: alvo, Nome: m[1], Status: st})
			continue
		}
		if m := cargoSaida.FindStringSubmatch(l); m != nil {
			fechar()
			atual = alvo + "::" + m[1]
			continue
		}
		if atual != "" {
			if strings.HasPrefix(l, "failures:") || strings.HasPrefix(l, "test result:") {
				fechar()
				continue
			}
			saida.WriteString(l + "\n")
		}
	}
	fechar()
	if len(out) == 0 {
		return nil, fmt.Errorf("nenhum teste na saída do cargo test")
	}
	return out, nil
}

// ---------- comando: suíte sem relatório padrão (npm test de runner desconhecido, make test...) ----------
// A esteira grava <nome>.json = {"nome": "...", "codigo": N} e <nome>.log ao lado. Vira um caso só:
// a suíte inteira passou ou falhou, com o log como evidência.

func LerComando(b []byte, dir string) ([]Caso, error) {
	var c struct {
		Nome   string `json:"nome"`
		Codigo *int   `json:"codigo"`
		Log    string `json:"log"`
	}
	if err := json.Unmarshal(b, &c); err != nil || c.Nome == "" || c.Codigo == nil {
		return nil, fmt.Errorf("resultado de comando inválido (espera {\"nome\":...,\"codigo\":N})")
	}
	k := Caso{Classe: "comando", Nome: c.Nome, Status: nucleo.Passou}
	if *c.Codigo != 0 {
		k.Status = nucleo.Falhou
	}
	if c.Log != "" {
		log := filepath.Join(dir, filepath.Base(c.Log))
		if t, err := os.ReadFile(log); err == nil { // #nosec G304 -- arquivo irmão do resultado, só o nome-base
			k.Saida = limitar(ansi.ReplaceAllString(string(t), ""))
			if k.Status == nucleo.Falhou {
				k.Mensagem = fmt.Sprintf("saiu com código %d\n%s", *c.Codigo, ultimasLinhas(k.Saida, 12))
			}
			k.Anexos = []string{log}
		}
	}
	return []Caso{k}, nil
}
