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
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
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

type Pedido struct {
	Repo      string // dono/nome
	Tarball   []byte // código da branch padrão
	Zest      string // binário do gerador ZEST (vazio: esteira sem a base do ZEST)
	EqaCommit string
	PeCommit  string
	PeRepo    string
	Ambientes []string
	Sistemas  []string // linux, windows
	PastaTemp string
	// Plataforma: github (padrão), gitlab ou azure.
	Plataforma string
}

type ReceitaInfo struct {
	Nome    string `json:"nome"`
	Pilha   string `json:"pilha"`
	Ferram  string `json:"ferram"`
	Dir     string `json:"dir"`
	Formato string `json:"formato"`
	SoLinux bool   `json:"soLinux"`
}

type Esteira struct {
	Repo       string        `json:"repo"`
	Pilhas     []string      `json:"pilhas"`
	Receitas   []ReceitaInfo `json:"receitas"`
	Sistemas   []string      `json:"sistemas"`
	JobsZest   []string      `json:"jobsZest"`
	Jobs       []string      `json:"jobs"`
	CI         string        `json:"ci"`
	QaIni      string        `json:"qaIni"`
	TemQaIni   bool          `json:"temQaIni"`
	Avisos     []string      `json:"avisos"`
	SemTestes  bool          `json:"semTestes"`
	Travavel   bool          `json:"travavel"`  // o GitHub deixa travar o merge (público ou plano pago); o painel preenche
	Suportado  bool          `json:"suportado"` // sempre true: toda stack ganha esteira (sem testes, o portão só avisa)
	Plataforma string        `json:"plataforma"`
	Arquivo    string        `json:"arquivo"` // onde a esteira fica no repositório
	EqaCommit  string        `json:"eqaCommit"`
	PeCommit   string        `json:"peCommit"`
}

const baseMinima = `name: ci

on:
  push:
    branches: [main]

permissions:
  contents: read

concurrency:
  group: ${{ github.workflow }}-${{ github.ref }}
  cancel-in-progress: ${{ github.event_name == 'pull_request' }}

jobs:
`

// Montar extrai o código, roda o gerador do ZEST (se houver), detecta como cada parte testa e
// monta a esteira completa.
func Montar(ctx context.Context, p Pedido) (*Esteira, error) {
	if len(p.Sistemas) == 0 {
		p.Sistemas = []string{"linux", "windows"}
	}
	dir, err := os.MkdirTemp(p.PastaTemp, "fabrica-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	arquivos, err := extrair(p.Tarball, dir)
	if err != nil {
		return nil, fmt.Errorf("extrair código: %w", err)
	}
	return montarPasta(ctx, p, dir, arquivos)
}

// MontarPasta monta a esteira de um repositório já em disco (eqa esteira gerar).
func MontarPasta(ctx context.Context, p Pedido, dir string) (*Esteira, error) {
	arquivos := map[string]bool{}
	err := filepath.WalkDir(dir, func(c string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, c)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if n := d.Name(); rel != "." && (n == ".git" || n == "node_modules" || n == ".qa") {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			arquivos[rel] = true
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return montarPasta(ctx, p, dir, arquivos)
}

func montarPasta(ctx context.Context, p Pedido, dir string, arquivos map[string]bool) (*Esteira, error) {
	if len(p.Sistemas) == 0 {
		p.Sistemas = []string{"linux", "windows"}
	}
	raiz, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = raiz.Close() }()
	lista := make([]string, 0, len(arquivos))
	for k := range arquivos {
		lista = append(lista, k)
	}
	sort.Strings(lista)
	ra := repoArqs{raiz: raiz, lista: lista, tem: arquivos}

	// listas nunca nulas: o front lê .length direto
	e := &Esteira{Repo: p.Repo, EqaCommit: p.EqaCommit, PeCommit: p.PeCommit, Pilhas: []string{}, Receitas: []ReceitaInfo{},
		Avisos: []string{}, JobsZest: []string{}, Jobs: []string{}, Sistemas: p.Sistemas, Suportado: true}
	e.TemQaIni = arquivos["qa.ini"]
	rs := detectarReceitas(ra)
	vistas := map[string]bool{}
	for _, r := range rs {
		e.Receitas = append(e.Receitas, ReceitaInfo{r.Nome(), r.Pilha, r.Ferram, r.Dir, r.Formato, r.SoLinux})
		if !vistas[r.Pilha] {
			vistas[r.Pilha] = true
			e.Pilhas = append(e.Pilhas, r.Pilha)
		}
	}
	e.SemTestes = len(rs) == 0
	if e.SemTestes {
		e.Avisos = append(e.Avisos, "Nenhum teste automatizado encontrado: o portão de QA vai aprovar com aviso \"sem evidência\" até existir teste. Quando houver, troque ExigirExecucao=nao por sim no qa.ini.")
	}
	e.QaIni = qaIni(nomeCurto(p.Repo), !e.SemTestes)
	switch p.Plataforma {
	case GitLab:
		e.Plataforma, e.Arquivo = GitLab, ".gitlab-ci.yml"
		if arquivos[e.Arquivo] {
			e.Avisos = append(e.Avisos, "O repositório já tem .gitlab-ci.yml: o MR substitui esse arquivo (revise o diff antes do merge).")
		}
		e.CI = gerarGitLab(e, p, rs, ra)
		e.Jobs = jobsTopo(e.CI)
		e.Avisos = append(e.Avisos, avisosWindows(p, rs, e.Jobs)...)
		return e, nil
	case Azure:
		e.Plataforma, e.Arquivo = Azure, "azure-pipelines.yml"
		if arquivos[e.Arquivo] {
			e.Avisos = append(e.Avisos, "O repositório já tem azure-pipelines.yml: o PR substitui esse arquivo (revise o diff antes do merge).")
		}
		e.CI = gerarAzure(e, p, rs, ra)
		e.Jobs = jobsAzure(e.CI)
		return e, nil
	}
	e.Plataforma, e.Arquivo = GitHub, ".github/workflows/ci.yml"

	base := ""
	if p.Zest != "" {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, p.Zest, "pipeline", "-skip", "exemplos,examples,fixtures,testdata,vendor", ".") // #nosec G204 -- binário configurado pelo operador; argumentos fixos
		cmd.Dir = dir
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		if err := cmd.Run(); err != nil {
			e.Avisos = append(e.Avisos, "Gerador do ZEST falhou ("+strings.TrimSpace(errb.String())+"): a esteira sai sem a base de build e segurança.")
		} else if jobsDe(out.String()) != nil {
			var notas []string
			base, notas = ajustarZest(out.String(), arquivos, func(a string) string {
				b, err := raiz.ReadFile(a)
				if err != nil {
					return ""
				}
				return string(b)
			})
			e.Avisos = append(e.Avisos, notas...)
		}
	} else {
		e.Avisos = append(e.Avisos, "Gerador do ZEST não configurado no servidor: a esteira sai sem a base de build e segurança.")
	}
	if base == "" {
		base = baseMinima
		if p.Zest != "" {
			e.Avisos = append(e.Avisos, "O ZEST não reconheceu a stack deste repositório: a esteira traz testes, promoção e portão de QA, sem os jobs de build e segurança do ZEST.")
		}
	}
	e.JobsZest = append(e.JobsZest, jobsDe(base)...)
	if arquivos[".github/workflows/ci.yml"] {
		e.Avisos = append(e.Avisos, "O repositório já tem .github/workflows/ci.yml: o PR substitui esse arquivo (revise o diff antes do merge).")
	}
	e.CI = completar(base, e, p, rs, ra)
	e.Jobs = append(e.Jobs, jobsDe(e.CI)...)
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

func completar(base string, e *Esteira, p Pedido, rs []Receita, ra repoArqs) string {
	amb := strings.Join(p.Ambientes, ", ")
	gatilho := fmt.Sprintf("on:\n  push:\n    branches: [%s]\n  pull_request:\n    branches: [%s]\n  workflow_dispatch:\n\n", amb, amb)
	if loc := reOn.FindStringIndex(base); loc != nil {
		base = base[:loc[0]] + gatilho + base[loc[1]-1:]
	}
	var b strings.Builder
	b.WriteString("# Esteira montada pela Esteira QA (fábrica) para " + e.Repo + ":\n" +
		"#   base         ZEST Pipeline (Mundo ZEST): build, segurança e imagens\n" +
		"#   promocao     pe esteira conferir (proibido-entrada): nada pula " + strings.Join(p.Ambientes, " → ") + "\n" +
		"#   testes       a suíte de cada stack em " + strings.Join(p.Sistemas, " e ") + "\n" +
		"#   portao-qa    eqa: os resultados de todos os sistemas viram evidência; falha em um só já conta\n" +
		"#   esteira-ok   único check exigido pelas regras das branches\n")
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
          # o checkout com fetch-depth: 0 já trouxe todas as branches (e funciona em repositório privado)
          # só os ambientes que já existem (na primeira esteira, dev e hml ainda não foram criados)
          amb=""
          for a in %[5]s; do
            if git show-ref --verify --quiet "refs/remotes/origin/$a"; then amb="$amb,$a"; fi
          done
          amb="${amb#,}"
          if [ -z "$amb" ]; then echo "nenhum ambiente existe ainda: nada a conferir"; exit 0; fi
          echo "ambientes: $amb"
          "$RUNNER_TEMP/pe/pe" esteira conferir --ambientes "$amb"
`, acaoCheckout, p.PeRepo, p.PeCommit, acaoDotnet, strings.Join(p.Ambientes, " "))

	runner := map[string]string{"linux": "ubuntu-latest", "windows": "windows-latest", "macos": "macos-latest"}
	if len(rs) > 0 {
		b.WriteString(`
  # A suíte de cada stack em cada sistema. Ninguém decide aqui: falha de teste não derruba o job
  # (|| true); quem decide é o portão, com todas as execuções na mão.
  testes:
    name: Testes (${{ matrix.so }})
    runs-on: ${{ matrix.runner }}
    timeout-minutes: 60
    strategy:
      fail-fast: false
      matrix:
        include:
`)
		for _, so := range p.Sistemas {
			fmt.Fprintf(&b, "          - so: %s\n            runner: %s\n", so, runner[so])
		}
		fmt.Fprintf(&b, `    defaults:
      run:
        shell: bash
    env:
      CI: "true"
      GOTOOLCHAIN: auto
    steps:
      - uses: %s
        with:
          persist-credentials: false
      - name: Pasta de resultados
        run: |
          RES="$PWD/_resultados"
          if command -v cygpath >/dev/null; then RES="$(cygpath -m "$RES")"; fi
          mkdir -p "$RES" && echo "RES=$RES" >> "$GITHUB_ENV"
`, acaoCheckout)
		b.WriteString(preparos(rs, ra))
		for _, r := range rs {
			b.WriteString(r.passos)
		}
		fmt.Fprintf(&b, `      - uses: %s
        if: always()
        with:
          name: resultados-${{ matrix.so }}
          path: _resultados
          if-no-files-found: warn
          retention-days: 30
`, acaoArtefato)
	}

	fmt.Fprintf(&b, `
  # Portão de QA com o eqa fixado por commit (não o código do PR). Barrado = esteira-ok vermelho
  # = merge recusado. O relatório e o registro da rodada ficam no artefato qa-relatorio.
  portao-qa:
    name: Portão de QA (eqa)
`)
	if len(rs) > 0 {
		b.WriteString("    needs: [testes]\n    if: always()\n")
	}
	fmt.Fprintf(&b, `    runs-on: ubuntu-latest
    timeout-minutes: 20
    env:
      EQA_COMMIT: %[1]s
    steps:
      - uses: %[2]s
        with:
          persist-credentials: false
      - uses: %[3]s
        with:
          go-version: stable
          cache: false
      - name: Instalar eqa fixado
        run: |
          GOTOOLCHAIN=auto GOBIN="$RUNNER_TEMP/bin" go install "github.com/VelosoSolutionP/esteira-qa/cmd/eqa@$EQA_COMMIT"
          echo "$RUNNER_TEMP/bin" >> "$GITHUB_PATH"
`, p.EqaCommit, acaoCheckout, acaoGo)
	if len(rs) > 0 {
		fmt.Fprintf(&b, `      - uses: %s
        with:
          pattern: resultados-*
          path: _r
`, acaoBaixar)
	}
	b.WriteString(`      - name: Portão de QA
        run: |
          set +e
          eqa rodada nova || exit 2
          if [ -f qa/plano.json ]; then eqa plano qa/plano.json || exit 2; fi
          falta=0
          imp() { fmt=$1; so=$2; shift 2; for f in "$@"; do [ -f "$f" ] || continue; eqa importar "$fmt" "$f" --config "$so" || echo "::warning::não deu para importar $f"; done; }
`)
	if len(rs) > 0 {
		fmt.Fprintf(&b, "          for so in %s; do\n", strings.Join(p.Sistemas, " "))
		b.WriteString(`            d="_r/resultados-$so"
            if [ ! -d "$d" ]; then echo "::error::os testes em $so não rodaram (veja o job Testes ($so))"; falta=1; continue; fi
`)
		for _, r := range rs {
			if r.SoLinux {
				b.WriteString(`            if [ "$so" = linux ]; then `)
			} else {
				b.WriteString("            ")
			}
			if strings.Contains(r.glob, "**") || strings.Contains(r.glob, "/") {
				pasta := strings.SplitN(r.glob, "/", 2)[0]
				ext := path.Ext(r.glob)
				fmt.Fprintf(&b, `imp %s "$so" $(find "$d/%s" -name '*%s' 2>/dev/null)`, r.Formato, pasta, ext)
			} else {
				fmt.Fprintf(&b, `imp %s "$so" "$d/%s"`, r.Formato, r.glob)
			}
			if r.SoLinux {
				b.WriteString("; fi")
			}
			b.WriteString("\n")
		}
		b.WriteString("          done\n")
	}
	fmt.Fprintf(&b, `          eqa portao --relatorio qa-relatorio
          codigo=$?
          cp -r .qa qa-relatorio/registro 2>/dev/null
          if [ "$falta" = 1 ] && [ "$codigo" = 0 ]; then codigo=1; fi
          exit $codigo
      - uses: %s
        if: always()
        with:
          name: qa-relatorio
          path: qa-relatorio
          retention-days: 90
`, acaoArtefato)

	needs := append(append([]string{}, e.JobsZest...), "promocao", "portao-qa")
	if len(rs) > 0 {
		needs = append(needs, "testes")
	}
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
                   if v["result"] != "success" and not (k == "promocao" and v["result"] == "skipped")}
          for k, r in ruins.items(): print(f"::error::{k}: {r}")
          sys.exit(1 if ruins else 0)'
`, amb, strings.Join(needs, ", "))
	return b.String()
}

func qaIni(projeto string, exigir bool) string {
	ex := "sim"
	if !exigir {
		ex = "nao\n; ↑ sem testes automatizados ainda: troque para sim quando existirem"
	}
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
ExigirExecucao=` + ex + `
`
}
