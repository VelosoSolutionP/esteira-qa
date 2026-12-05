// Package fabrica monta a esteira de um repositório: a base vem do gerador do ZEST Pipeline
// (zest pipeline <pasta>) e a fábrica completa com o que a esteira da VelosoSolution exige:
// promoção de ambiente (pe), portão de QA (eqa) e o agregador esteira-ok, único check exigido.
package fabrica

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Ações fixadas por SHA (as mesmas que o ZEST usa).
const (
	acaoCheckout = "actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1"
	acaoGo       = "actions/setup-go@b7ad1dad31e06c5925ef5d2fc7ad053ef454303e # v7.0.0"
	acaoDotnet   = "actions/setup-dotnet@67a3573c9a986a3f9c594539f4ab511d57bb3ce9"
	acaoArtefato = "actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9"
)

type Pilha string

const (
	PilhaGo     Pilha = "go"
	PilhaDotnet Pilha = ".net"
)

type Pedido struct {
	Repo      string // dono/nome
	Tarball   []byte // código da branch padrão
	Zest      string // binário do zest
	EqaCommit string
	PeCommit  string
	PeRepo    string
	Ambientes []string
	PastaTemp string
}

type Esteira struct {
	Repo      string   `json:"repo"`
	Pilhas    []Pilha  `json:"pilhas"`
	JobsZest  []string `json:"jobsZest"`
	Jobs      []string `json:"jobs"`
	CI        string   `json:"ci"`
	QaIni     string   `json:"qaIni"`
	TemQaIni  bool     `json:"temQaIni"`
	Avisos    []string `json:"avisos"`
	Suportado bool     `json:"suportado"`
	EqaCommit string   `json:"eqaCommit"`
	PeCommit  string   `json:"peCommit"`
}

// Montar extrai o código, roda o gerador do ZEST e completa a esteira.
func Montar(ctx context.Context, p Pedido) (*Esteira, error) {
	dir, err := os.MkdirTemp(p.PastaTemp, "fabrica-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	arquivos, err := extrair(p.Tarball, dir)
	if err != nil {
		return nil, fmt.Errorf("extrair código: %w", err)
	}
	// listas nunca nulas: o front lê .length direto
	e := &Esteira{Repo: p.Repo, EqaCommit: p.EqaCommit, PeCommit: p.PeCommit, Pilhas: []Pilha{}, Avisos: []string{}, JobsZest: []string{}, Jobs: []string{}}
	e.Pilhas = append(e.Pilhas, detectar(arquivos)...)
	e.TemQaIni = arquivos["qa.ini"]
	e.Suportado = len(e.Pilhas) > 0

	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, p.Zest, "pipeline", "-skip", "exemplos,examples,fixtures,testdata,vendor", ".") // #nosec G204 -- binário configurado pelo operador; argumentos fixos
	cmd.Dir = dir
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("gerador do ZEST: %v: %s", err, strings.TrimSpace(errb.String()))
	}
	base := out.String()
	e.JobsZest = append(e.JobsZest, jobsDe(base)...)
	if len(e.JobsZest) == 0 {
		return nil, errors.New("o ZEST não gerou nenhum job para este repositório")
	}
	if !e.Suportado {
		e.Avisos = append(e.Avisos, "Portão de QA: ainda importa testes de Go (go test -json) e .NET (TRX). Este repositório não tem nenhum dos dois; o portão ficaria sempre barrado.")
	}
	if arquivos[".github/workflows/ci.yml"] {
		e.Avisos = append(e.Avisos, "O repositório já tem .github/workflows/ci.yml: o PR substitui esse arquivo (revise o diff antes do merge).")
	}
	e.CI = completar(base, e, p)
	e.Jobs = append(e.Jobs, jobsDe(e.CI)...)
	e.QaIni = qaIni(nomeCurto(p.Repo))
	return e, nil
}

func nomeCurto(repo string) string { return path.Base(repo) }

// extrair lê o tarball do GitHub (raiz <dono>-<repo>-<sha>/) e grava só arquivos regulares,
// sem caminhos absolutos nem "..", dentro de dir (os.Root impede fuga por link).
func extrair(tgz []byte, dir string) (map[string]bool, error) {
	raiz, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = raiz.Close() }()
	gz, err := gzip.NewReader(bytes.NewReader(tgz))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(gz)
	vistos := map[string]bool{}
	var total int64
	for n := 0; ; n++ {
		h, err := tr.Next()
		if err == io.EOF {
			return vistos, nil
		}
		if err != nil {
			return nil, err
		}
		if n > 200000 {
			return nil, errors.New("repositório grande demais")
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		partes := strings.SplitN(h.Name, "/", 2)
		if len(partes) != 2 || partes[1] == "" {
			continue
		}
		rel := path.Clean(partes[1])
		if path.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, "../") || strings.Contains(rel, "node_modules/") {
			continue
		}
		total += h.Size
		if h.Size > 64<<20 || total > 1<<30 {
			continue // binários enormes não interessam ao gerador
		}
		if err := raiz.MkdirAll(path.Dir(rel), 0o750); err != nil {
			return nil, err
		}
		f, err := raiz.OpenFile(rel, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			return nil, err
		}
		_, err = io.Copy(f, io.LimitReader(tr, h.Size))
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return nil, err
		}
		vistos[rel] = true
	}
}

func detectar(arqs map[string]bool) []Pilha {
	var goMod, csproj bool
	for a := range arqs {
		switch {
		case path.Base(a) == "go.mod":
			goMod = true
		case strings.HasSuffix(a, ".csproj") || strings.HasSuffix(a, ".sln") || strings.HasSuffix(a, ".slnx"):
			csproj = true
		}
	}
	var out []Pilha
	if goMod {
		out = append(out, PilhaGo)
	}
	if csproj {
		out = append(out, PilhaDotnet)
	}
	return out
}

var reJob = regexp.MustCompile(`(?m)^  ([A-Za-z0-9_-]+):\s*$`)

func jobsDe(yml string) []string {
	i := strings.Index(yml, "\njobs:")
	if i < 0 {
		return nil
	}
	var out []string
	for _, m := range reJob.FindAllStringSubmatch(yml[i:], -1) {
		out = append(out, m[1])
	}
	return out
}

var reOn = regexp.MustCompile(`(?ms)^on:\n.*?\n(?:\S)`)

func completar(base string, e *Esteira, p Pedido) string {
	amb := strings.Join(p.Ambientes, ", ")
	gatilho := fmt.Sprintf("on:\n  push:\n    branches: [%s]\n  pull_request:\n    branches: [%s]\n  workflow_dispatch:\n\n", amb, amb)
	if loc := reOn.FindStringIndex(base); loc != nil {
		base = base[:loc[0]] + gatilho + base[loc[1]-1:]
	}
	cab := "# Esteira montada pela Esteira QA (fábrica) para " + e.Repo + ":\n" +
		"#   base         ZEST Pipeline (Mundo ZEST): build, testes, segurança e imagens\n" +
		"#   promocao     pe esteira conferir (proibido-entrada): nada pula " + strings.Join(p.Ambientes, " → ") + "\n" +
		"#   portao-qa    eqa: testes viram evidência e passam pela política do qa.ini\n" +
		"#   esteira-ok   único check exigido pelas regras das branches\n"
	var b strings.Builder
	b.WriteString(cab)
	b.WriteString(strings.TrimRight(base, "\n"))
	b.WriteString("\n")

	fmt.Fprintf(&b, `
  # Componente Esteira do proibido-entrada, fixado por commit: em PR, nada pula ambiente
  # e nada entra com histórico divergente (hotfix que não voltou para os ambientes de baixo).
  promocao:
    name: Promoção de ambiente (pe)
    if: github.event_name == 'pull_request'
    runs-on: ubuntu-latest
    timeout-minutes: 15
    steps:
      - uses: %[1]s
        with:
          fetch-depth: 0
          persist-credentials: false
      - uses: %[1]s
        with:
          repository: %[2]s
          ref: %[3]s
          path: _pe
          persist-credentials: false
      - uses: %[4]s
        with:
          dotnet-version: 10.0.x
      - name: Compilar pe
        run: dotnet build _pe/src/ProibidoEntrada.Cli -c Release -o "$RUNNER_TEMP/pe"
      - name: pe esteira conferir
        run: |
          rm -rf _pe
          git fetch --no-tags origin '+refs/heads/*:refs/remotes/origin/*'
          "$RUNNER_TEMP/pe/pe" esteira conferir --ambientes %[5]s
`, acaoCheckout, p.PeRepo, p.PeCommit, acaoDotnet, strings.Join(p.Ambientes, ","))

	fmt.Fprintf(&b, `
  # Portão de QA com o eqa fixado por commit (não o código do PR). Barrado = esteira-ok vermelho
  # = merge recusado. O relatório e o registro da rodada ficam no artefato qa-relatorio.
  portao-qa:
    name: Portão de QA (eqa)
    runs-on: ubuntu-latest
    timeout-minutes: 30
    env:
      EQA_COMMIT: %[1]s
    steps:
      - uses: %[2]s
        with:
          persist-credentials: false
      - uses: %[3]s
        with:
          go-version: "1.26"
          cache: false
      - name: Instalar eqa fixado
        run: |
          GOTOOLCHAIN=auto GOBIN="$RUNNER_TEMP/bin" go install "github.com/VelosoSolutionP/esteira-qa/cmd/eqa@$EQA_COMMIT"
          echo "$RUNNER_TEMP/bin" >> "$GITHUB_PATH"
`, p.EqaCommit, acaoCheckout, acaoGo)
	for _, pl := range e.Pilhas {
		switch pl {
		case PilhaGo:
			b.WriteString(`      - name: Testes Go (go test -json)
        # quem decide é o portão: falha precisa ser classificada, não só "vermelho"
        run: |
          : > "$RUNNER_TEMP/go-test.json"
          for m in $(git ls-files '*go.mod' | grep -v -E '(^|/)(vendor|testdata|exemplos|examples)/'); do
            (cd "$(dirname "$m")" && GOTOOLCHAIN=auto go test -json -count=1 ./... >> "$RUNNER_TEMP/go-test.json") || true
          done
`)
		case PilhaDotnet:
			fmt.Fprintf(&b, `      - uses: %s
        with:
          dotnet-version: 10.0.x
      - name: Testes .NET (TRX)
        run: dotnet test --logger trx --results-directory "$RUNNER_TEMP/trx" || true
`, acaoDotnet)
		}
	}
	b.WriteString(`      - name: Portão de QA
        run: |
          eqa rodada nova
          if [ -f qa/plano.json ]; then eqa plano qa/plano.json; fi
`)
	for _, pl := range e.Pilhas {
		switch pl {
		case PilhaGo:
			b.WriteString("          eqa importar gotest \"$RUNNER_TEMP/go-test.json\" --config linux\n")
		case PilhaDotnet:
			b.WriteString("          if ls \"$RUNNER_TEMP\"/trx/*.trx >/dev/null 2>&1; then eqa importar trx \"$RUNNER_TEMP\"/trx/*.trx --config linux; fi\n")
		}
	}
	fmt.Fprintf(&b, `          eqa portao --relatorio qa-relatorio
      - name: Guardar registro da rodada
        if: always()
        run: if [ -d qa-relatorio ]; then cp -r .qa qa-relatorio/registro; fi
      - uses: %s
        if: always()
        with:
          name: qa-relatorio
          path: qa-relatorio
          retention-days: 90
`, acaoArtefato)

	needs := append(append([]string{}, e.JobsZest...), "promocao", "portao-qa")
	sort.Strings(needs)
	fmt.Fprintf(&b, `
  # Único check exigido nas branches %[1]s. "skipped" só vale para a promoção fora de PR.
  esteira-ok:
    name: esteira-ok
    if: always()
    needs: [%[2]s]
    runs-on: ubuntu-latest
    timeout-minutes: 5
    steps:
      - name: Conferir resultado dos jobs
        env:
          RESULTADOS: ${{ toJSON(needs) }}
        run: |
          echo "$RESULTADOS" | python3 -c '
          import json, sys
          ruins = {k: v["result"] for k, v in json.load(sys.stdin).items()
                   if v["result"] not in ("success",) and not (k == "promocao" and v["result"] == "skipped")}
          for k, r in ruins.items(): print(f"::error::{k}: {r}")
          sys.exit(1 if ruins else 0)'
`, amb, strings.Join(needs, ", "))
	return b.String()
}

func qaIni(projeto string) string {
	return `; Esteira QA: política do portão de QA deste repositório (o job portao-qa lê este arquivo).
; Requisitos, riscos e cenários manuais vão em qa/plano.json (opcional).
[Projeto]
Nome=` + projeto + `

[Portao]
MaxDefeitosCriticos=0
MaxDefeitosAltos=0
MaxDefeitosMedios=-1
CoberturaMinima=100
FalhaSemTriagem=barrar
PermitirNaoExecutados=nao
ExigirExecucao=sim
`
}
