package fabrica

import (
	"fmt"
	"regexp"
	"strings"
)

// gerarAzure monta o azure-pipelines.yml com a mesma régua: testes por stack em Linux e Windows
// (agentes hospedados, que já trazem .NET, Node, Python, Java, Go, PHP, Ruby e Rust), segurança e
// imagens com Trivy, promoção com o pe, portão de QA com o eqa e esteira_ok. O merge fica travado pela
// política de branch "Build validation" (fabrica.ProtegerAzure).
func gerarAzure(e *Esteira, p Pedido, rs []Receita, ra repoArqs) string {
	vm := map[string]string{"linux": "ubuntu-latest", "windows": "windows-latest", "macos": "macOS-latest"}
	var b strings.Builder
	amb := strings.Join(p.Ambientes, ", ")
	fmt.Fprintf(&b, `# Esteira montada pela Esteira QA (fábrica) para %[1]s (Azure Pipelines):
#   testes       a suíte de cada stack em %[2]s
#   seguranca    Trivy no repositório: segredos, configuração e dependências
#   imagem_*     cada Dockerfile construído e varrido pelo Trivy
#   promocao     pe esteira conferir (proibido-entrada): nada pula %[3]s
#   portao_qa    eqa: os resultados de todos os sistemas viram evidência; falha em um só já conta
#   esteira_ok   exigido pela política de branch (Build validation)

trigger:
  branches:
    include: [%[4]s]
pr:
  branches:
    include: [%[4]s]

variables:
  CI: "true"
  GOTOOLCHAIN: auto

jobs:
`, e.Repo, strings.Join(p.Sistemas, " e "), strings.Join(p.Ambientes, " → "), amb)

	// receitas que não têm ferramenta nos agentes hospedados: contêiner, só Linux
	var hosp, cont []Receita
	for _, r := range rs {
		if strings.HasPrefix(r.setup, "dart") || strings.HasPrefix(r.setup, "flutter") {
			cont = append(cont, r)
		} else {
			hosp = append(hosp, r)
		}
	}
	var deps []string
	if len(hosp) > 0 {
		deps = append(deps, "testes")
		b.WriteString("  - job: testes\n    displayName: Testes ($(so))\n    timeoutInMinutes: 60\n    strategy:\n      matrix:\n")
		for _, so := range p.Sistemas {
			fmt.Fprintf(&b, "        %s:\n          so: %s\n          imagem: %s\n", so, so, vm[so])
		}
		b.WriteString("    pool:\n      vmImage: $(imagem)\n    steps:\n      - checkout: self\n")
		b.WriteString(`      - bash: |
          RES="$(Build.SourcesDirectory)/_resultados"
          if command -v cygpath >/dev/null; then RES="$(cygpath -m "$RES")"; fi
          mkdir -p "$RES" && echo "##vso[task.setvariable variable=RES]$RES"
        displayName: Pasta de resultados
`)
		b.WriteString(preparosAzure(hosp))
		for _, r := range hosp {
			for _, ps := range passosDe(r) {
				fmt.Fprintf(&b, "      - bash: |\n%s        displayName: %s\n", indentar("set +e\n"+ps.Corpo+"\nexit 0", "          "), yamlQ(ps.Nome))
				if ps.Dir != "." {
					fmt.Fprintf(&b, "        workingDirectory: %s\n", yamlQ(ps.Dir))
				}
				if ps.SoLinux {
					b.WriteString("        condition: and(succeededOrFailed(), eq(variables['Agent.OS'], 'Linux'))\n")
				} else {
					b.WriteString("        condition: succeededOrFailed()\n")
				}
			}
		}
		b.WriteString("      - publish: _resultados\n        artifact: resultados-$(so)\n        condition: always()\n")
	}
	if len(cont) > 0 {
		deps = append(deps, "testes_conteiner")
		b.WriteString("\n  - job: testes_conteiner\n    displayName: Testes (linux, Dart/Flutter)\n    pool:\n      vmImage: ubuntu-latest\n")
		fmt.Fprintf(&b, "    container: %s\n    steps:\n      - checkout: self\n", imagemDoSetup(cont[0].setup))
		b.WriteString("      - bash: mkdir -p _resultados && echo \"##vso[task.setvariable variable=RES]$(Build.SourcesDirectory)/_resultados\"\n")
		for _, r := range cont {
			for _, ps := range passosDe(r) {
				fmt.Fprintf(&b, "      - bash: |\n%s        displayName: %s\n        condition: succeededOrFailed()\n", indentar("set +e\n"+ps.Corpo+"\nexit 0", "          "), yamlQ(ps.Nome))
				if ps.Dir != "." {
					fmt.Fprintf(&b, "        workingDirectory: %s\n", yamlQ(ps.Dir))
				}
			}
		}
		b.WriteString("      - publish: _resultados\n        artifact: resultados-conteiner\n        condition: always()\n")
	}

	fmt.Fprintf(&b, `
  - job: seguranca
    displayName: Segurança do repositório (Trivy)
    pool:
      vmImage: ubuntu-latest
    steps:
      - checkout: self
      - bash: docker run --rm -v "$(Build.SourcesDirectory):/src" %s fs --scanners vuln,secret,misconfig --severity HIGH,CRITICAL --ignore-unfixed --exit-code 1 --skip-dirs /src/node_modules /src
        displayName: Trivy
`, imagemTrivy)
	deps = append(deps, "seguranca")

	for i, im := range imagensDo(ra) {
		n := fmt.Sprintf("imagem_%d", i+1)
		deps = append(deps, n)
		fmt.Fprintf(&b, `
  - job: %[1]s
    displayName: Imagem %[2]s
    pool:
      vmImage: ubuntu-latest
    steps:
      - checkout: self
      - bash: docker build -t esteira/%[1]s:$(Build.BuildId) -f %[3]s %[4]s
        displayName: Build
      - bash: docker run --rm -v /var/run/docker.sock:/var/run/docker.sock %[5]s image --severity HIGH,CRITICAL --ignore-unfixed --exit-code 1 esteira/%[1]s:$(Build.BuildId)
        displayName: Trivy
`, n, im.Dockerfile, shellQ(im.Dockerfile), shellQ(im.Contexto), imagemTrivy)
	}

	fmt.Fprintf(&b, `
  - job: promocao
    displayName: Promoção de ambiente (pe)
    condition: eq(variables['Build.Reason'], 'PullRequest')
    pool:
      vmImage: ubuntu-latest
    variables:
      PE_COMMIT: %[1]s
    steps:
      - checkout: self
        fetchDepth: 0
        persistCredentials: true
      - task: UseDotNet@2
        inputs:
          packageType: sdk
          version: 10.x
      - bash: |
          git clone --quiet https://github.com/%[2]s.git /tmp/pe && git -C /tmp/pe checkout --quiet "$PE_COMMIT"
          dotnet build /tmp/pe/src/ProibidoEntrada.Cli -c Release -o /tmp/pe-bin
          git fetch --quiet origin '+refs/heads/*:refs/remotes/origin/*'
          amb=""
          for a in %[3]s; do
            if git show-ref --verify --quiet "refs/remotes/origin/$a"; then amb="$amb,$a"; fi
          done
          amb="${amb#,}"
          if [ -z "$amb" ]; then echo "nenhum ambiente existe ainda: nada a conferir"; exit 0; fi
          /tmp/pe-bin/pe esteira conferir --ambientes "$amb" --formato azure
        displayName: pe esteira conferir
`, p.PeCommit, p.PeRepo, strings.Join(p.Ambientes, " "))

	b.WriteString("\n  - job: portao_qa\n    displayName: Portão de QA (eqa)\n")
	if len(rs) > 0 {
		var td []string
		for _, d := range deps {
			if strings.HasPrefix(d, "testes") {
				td = append(td, d)
			}
		}
		fmt.Fprintf(&b, "    dependsOn: [%s]\n    condition: always()\n", strings.Join(td, ", "))
	} else {
		b.WriteString("    dependsOn: []\n")
	}
	fmt.Fprintf(&b, `    pool:
      vmImage: ubuntu-latest
    variables:
      EQA_COMMIT: %s
    steps:
      - checkout: self
      - download: current
        patterns: 'resultados-*/**'
        condition: always()
      - bash: |
          set +e
          GOBIN=/tmp/bin go install "github.com/VelosoSolutionP/esteira-qa/cmd/eqa@$EQA_COMMIT" || exit 2
          export PATH="/tmp/bin:$PATH"
          eqa rodada nova || exit 2
          if [ -f qa/plano.json ]; then eqa plano qa/plano.json || exit 2; fi
          falta=0
          imp() { fmt=$1; so=$2; shift 2; for f in "$@"; do [ -f "$f" ] || continue; eqa importar "$fmt" "$f" --config "$so" || echo "##vso[task.logissue type=warning]não deu para importar $f"; done; }
`, p.EqaCommit)
	if len(rs) > 0 {
		sis := []string{}
		if len(hosp) > 0 {
			sis = append(sis, p.Sistemas...)
		}
		if len(cont) > 0 {
			sis = append(sis, "conteiner")
		}
		fmt.Fprintf(&b, "          for so in %s; do\n", strings.Join(sis, " "))
		b.WriteString(`            d="$(Pipeline.Workspace)/resultados-$so"
            if [ ! -d "$d" ]; then echo "##vso[task.logissue type=error]os testes em $so não rodaram"; falta=1; continue; fi
`)
		imps := importacoes(rs)
		// a suíte em contêiner é Linux: o resultado dela conta como linux
		imps = strings.ReplaceAll(imps, `"$so"`, `"${so/conteiner/linux}"`)
		b.WriteString(indentar(imps, "            "))
		b.WriteString("          done\n")
	}
	b.WriteString(`          eqa portao --formato azure --relatorio qa-relatorio
          codigo=$?
          cp -r .qa qa-relatorio/registro 2>/dev/null
          if [ "$falta" = 1 ] && [ "$codigo" = 0 ]; then codigo=1; fi
          exit $codigo
        displayName: Portão de QA
      - publish: qa-relatorio
        artifact: qa-relatorio
        condition: always()
`)
	deps = append(deps, "portao_qa")

	// esteira_ok: tudo verde; a promoção pode ser pulada (fora de PR)
	conds := []string{"in(dependencies.promocao.result, 'Succeeded', 'Skipped')"}
	for _, d := range deps {
		conds = append(conds, fmt.Sprintf("eq(dependencies.%s.result, 'Succeeded')", d))
	}
	fmt.Fprintf(&b, `
  - job: esteira_ok
    displayName: esteira-ok
    dependsOn: [%s, promocao]
    condition: and(%s)
    pool:
      vmImage: ubuntu-latest
    steps:
      - checkout: none
      - bash: echo "todas as etapas da esteira passaram"
`, strings.Join(deps, ", "), strings.Join(conds, ", "))
	return b.String()
}

func preparosAzure(rs []Receita) string {
	var b strings.Builder
	feito := map[string]bool{}
	for _, r := range rs {
		k := strings.SplitN(r.setup, ":", 2)[0]
		if k == "" || feito[k] {
			continue
		}
		feito[k] = true
		switch k {
		case "dotnet":
			for _, v := range []string{"8.x", "9.x", "10.x"} {
				fmt.Fprintf(&b, "      - task: UseDotNet@2\n        inputs:\n          packageType: sdk\n          version: %s\n", v)
			}
		case "node":
			b.WriteString("      - task: NodeTool@0\n        inputs:\n          versionSpec: 22.x\n")
		case "python":
			b.WriteString("      - task: UsePythonVersion@0\n        inputs:\n          versionSpec: \"3.12\"\n")
		case "ruby":
			b.WriteString("      - task: UseRubyVersion@0\n        inputs:\n          versionSpec: \">= 3.2\"\n")
		}
	}
	return b.String()
}

var reJobAzure = regexp.MustCompile(`(?m)^  - job: (\w+)`)

func jobsAzure(yml string) []string {
	var out []string
	for _, m := range reJobAzure.FindAllStringSubmatch(yml, -1) {
		out = append(out, m[1])
	}
	return out
}

func yamlQ(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}
