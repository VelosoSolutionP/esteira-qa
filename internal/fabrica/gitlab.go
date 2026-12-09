package fabrica

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

const imagemTrivy = "aquasec/trivy:0.76.2"

var reDotnetSimples = regexp.MustCompile(`^dotnet test [^\n|&;]+\|\| true$`)

// gerarGitLab monta o .gitlab-ci.yml com a mesma régua da esteira do GitHub:
// testes por stack (Linux em contêiner; Windows no runner SaaS para .NET), segurança do
// repositório e das imagens com Trivy, promoção com o pe, portão de QA com o eqa e esteira-ok.
// O merge fica travado pela configuração do projeto "Pipelines must succeed" (fabrica.ProtegerGitLab).
func gerarGitLab(e *Esteira, p Pedido, rs []Receita, ra repoArqs) string {
	amb := strings.Join(p.Ambientes, "|")
	var b strings.Builder
	fmt.Fprintf(&b, `# Esteira montada pela Esteira QA (fábrica) para %[1]s (GitLab CI):
#   testes       a suíte de cada stack em %[2]s
#   seguranca    Trivy no repositório: segredos, configuração e dependências
#   imagem-*     cada Dockerfile construído e varrido pelo Trivy
#   promocao     pe esteira conferir (proibido-entrada): nada pula %[3]s
#   portao-qa    eqa: os resultados de todos os sistemas viram evidência; falha em um só já conta
#   esteira-ok   o merge exige pipeline verde (Settings → Merge requests → Pipelines must succeed)

workflow:
  rules:
    - if: $CI_PIPELINE_SOURCE == "merge_request_event"
    - if: $CI_COMMIT_BRANCH && $CI_OPEN_MERGE_REQUESTS
      when: never
    - if: $CI_COMMIT_BRANCH =~ /^(%[4]s)$/
    - if: $CI_PIPELINE_SOURCE == "web"

stages: [testes, seguranca, imagem, promocao, qa, final]

default:
  interruptible: true
  timeout: 60m
`, e.Repo, strings.Join(p.Sistemas, " e "), strings.Join(p.Ambientes, " → "), amb)

	var jobsTeste []string
	temWindows := false
	for _, so := range p.Sistemas {
		if so == "windows" {
			temWindows = true
		}
	}
	for i, r := range rs {
		nome := fmt.Sprintf("testes-linux-%d", i+1)
		jobsTeste = append(jobsTeste, nome)
		img := imagemDoSetup(r.setup)
		if r.setup == "" {
			img = "buildpack-deps:stable"
		}
		if r.Pilha == ".NET" {
			img = imagemDotnet(ra, r)
		}
		fmt.Fprintf(&b, "\n# %s\n%s:\n  stage: testes\n  image: %s\n", r.Nome(), nome, img)
		if strings.Contains(r.Ferram, "Testcontainers") {
			// Testcontainers precisa de um Docker: o serviço dind do próprio job
			b.WriteString("  services: [docker:27-dind]\n  variables:\n    CI: \"true\"\n    DOCKER_HOST: tcp://docker:2375\n    DOCKER_TLS_CERTDIR: \"\"\n    TESTCONTAINERS_HOST_OVERRIDE: docker\n  script:\n")
		} else {
			b.WriteString("  variables:\n    CI: \"true\"\n  script:\n")
		}
		b.WriteString("    - |\n      set +e\n      export RES=\"$CI_PROJECT_DIR/_resultados/linux\"; mkdir -p \"$RES\"\n")
		for _, ps := range passosDe(r) {
			corpo := ps.Corpo
			if ps.Dir != "." {
				corpo = "( cd " + shellQ(ps.Dir) + " || exit 0\n" + corpo + "\n)"
			}
			b.WriteString(indentar("# "+ps.Nome+"\n"+corpo, "      "))
		}
		b.WriteString("      exit 0\n  artifacts:\n    when: always\n    paths: [_resultados/]\n    expire_in: 30 days\n")

		// Windows: runner SaaS do GitLab (PowerShell, .NET instalado). Só a suíte .NET de um comando.
		if temWindows && !r.SoLinux && r.Pilha == ".NET" {
			ps := passosDe(r)
			if len(ps) == 1 && reDotnetSimples.MatchString(strings.TrimSpace(ps[0].Corpo)) {
				cmd := strings.TrimSuffix(strings.TrimSpace(ps[0].Corpo), " || true")
				cmd = strings.ReplaceAll(cmd, `"$RES`, `"$env:RES`)
				nw := fmt.Sprintf("testes-windows-%d", i+1)
				jobsTeste = append(jobsTeste, nw)
				fmt.Fprintf(&b, `
%s:
  stage: testes
  tags: [saas-windows-medium-amd64]
  script:
    - $env:RES = "$env:CI_PROJECT_DIR/_resultados/windows"; New-Item -ItemType Directory -Force $env:RES | Out-Null
    - %s; Write-Host "suíte concluída (o portão decide)"
  artifacts:
    when: always
    paths: [_resultados/]
    expire_in: 30 days
`, nw, cmd)
			}
		}
	}

	// segurança do repositório
	fmt.Fprintf(&b, `
seguranca:
  stage: seguranca
  needs: []
  image:
    name: %s
    entrypoint: [""]
  script:
    - trivy fs --scanners vuln,secret,misconfig --severity HIGH,CRITICAL --ignore-unfixed --exit-code 1 --skip-dirs node_modules .
`, imagemTrivy)

	// imagens: build no docker:dind e Trivy pelo socket do próprio dind
	var jobsImg []string
	for i, im := range imagensDo(ra) {
		n := fmt.Sprintf("imagem-%d", i+1)
		jobsImg = append(jobsImg, n)
		fmt.Fprintf(&b, `
# %[2]s (contexto %[3]s)
%[1]s:
  stage: imagem
  needs: []
  image: docker:27
  services: [docker:27-dind]
  variables:
    DOCKER_TLS_CERTDIR: "/certs"
  script:
    - docker build -t esteira/%[1]s:$CI_COMMIT_SHORT_SHA -f %[4]s %[5]s
    - docker run --rm -v /var/run/docker.sock:/var/run/docker.sock %[6]s image --severity HIGH,CRITICAL --ignore-unfixed --exit-code 1 esteira/%[1]s:$CI_COMMIT_SHORT_SHA
`, n, im.Dockerfile, im.Contexto, shellQ(im.Dockerfile), shellQ(im.Contexto), imagemTrivy)
	}

	// promoção
	fmt.Fprintf(&b, `
promocao:
  stage: promocao
  needs: []
  image: mcr.microsoft.com/dotnet/sdk:10.0
  rules:
    - if: $CI_PIPELINE_SOURCE == "merge_request_event"
  variables:
    GIT_DEPTH: "0"
    PE_COMMIT: %[1]s
  script:
    - git clone --quiet https://github.com/%[2]s.git /tmp/pe && git -C /tmp/pe checkout --quiet "$PE_COMMIT"
    - dotnet build /tmp/pe/src/ProibidoEntrada.Cli -c Release -o /tmp/pe-bin
    - git fetch --quiet origin '+refs/heads/*:refs/remotes/origin/*'
    - |
      amb=""
      for a in %[3]s; do
        if git show-ref --verify --quiet "refs/remotes/origin/$a"; then amb="$amb,$a"; fi
      done
      amb="${amb#,}"
      if [ -z "$amb" ]; then echo "nenhum ambiente existe ainda: nada a conferir"; exit 0; fi
      /tmp/pe-bin/pe esteira conferir --ambientes "$amb" --formato gitlab
`, p.PeCommit, p.PeRepo, strings.Join(p.Ambientes, " "))

	// portão de QA
	fmt.Fprintf(&b, "\nportao-qa:\n  stage: qa\n  image: golang:1\n  when: always\n")
	if len(jobsTeste) > 0 {
		b.WriteString("  needs:\n")
		for _, j := range jobsTeste {
			fmt.Fprintf(&b, "    - job: %s\n      artifacts: true\n", j)
		}
	} else {
		b.WriteString("  needs: []\n")
	}
	fmt.Fprintf(&b, `  variables:
    EQA_COMMIT: %s
    GOTOOLCHAIN: auto
  script:
    - GOBIN=/usr/local/bin go install "github.com/VelosoSolutionP/esteira-qa/cmd/eqa@$EQA_COMMIT"
    - |
      set +e
      eqa rodada nova || exit 2
      if [ -f qa/plano.json ]; then eqa plano qa/plano.json || exit 2; fi
      falta=0
      imp() { fmt=$1; so=$2; shift 2; for f in "$@"; do [ -f "$f" ] || continue; eqa importar "$fmt" "$f" --config "$so" || echo "aviso: não deu para importar $f"; done; }
`, p.EqaCommit)
	if len(rs) > 0 {
		sis := []string{"linux"}
		if temWindows && strings.Contains(strings.Join(jobsTeste, " "), "windows") {
			sis = append(sis, "windows")
		}
		fmt.Fprintf(&b, "      for so in %s; do\n", strings.Join(sis, " "))
		b.WriteString(`        d="_resultados/$so"
        if [ ! -d "$d" ]; then echo "os testes em $so não rodaram"; falta=1; continue; fi
`)
		b.WriteString(indentar(importacoes(rs), "        "))
		b.WriteString("      done\n")
	}
	b.WriteString(`      eqa portao --formato gitlab --relatorio qa-relatorio
      codigo=$?
      cp -r .qa qa-relatorio/registro 2>/dev/null
      if [ "$falta" = 1 ] && [ "$codigo" = 0 ]; then codigo=1; fi
      exit $codigo
  artifacts:
    when: always
    paths: [qa-relatorio/]
    expire_in: 90 days
`)

	// esteira-ok
	needs := append(append([]string{"seguranca", "portao-qa"}, jobsImg...), jobsTeste...)
	sort.Strings(needs)
	b.WriteString("\nesteira-ok:\n  stage: final\n  image: alpine:3\n  needs:\n")
	for _, n := range needs {
		fmt.Fprintf(&b, "    - job: %s\n      artifacts: false\n", n)
	}
	b.WriteString("    - job: promocao\n      artifacts: false\n      optional: true\n")
	b.WriteString("  script:\n    - echo \"todas as etapas da esteira passaram\"\n")
	return b.String()
}

// shellQ: aspas simples para o shell.
func shellQ(s string) string {
	if regexp.MustCompile(`^[A-Za-z0-9_./-]+$`).MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

var reJobTopo = regexp.MustCompile(`(?m)^([a-z0-9][a-z0-9-]*):\n`)

// jobsTopo: jobs de um .gitlab-ci.yml (chaves de topo que não são configuração).
func jobsTopo(yml string) []string {
	var out []string
	for _, m := range reJobTopo.FindAllStringSubmatch(yml, -1) {
		switch m[1] {
		case "workflow", "default", "stages", "variables":
			continue
		}
		out = append(out, m[1])
	}
	return out
}

// avisosWindows: o que não roda no Windows e por quê (GitLab e Azure).
func avisosWindows(p Pedido, rs []Receita, jobs []string) []string {
	quer := false
	for _, so := range p.Sistemas {
		quer = quer || so == "windows"
	}
	if !quer || len(rs) == 0 {
		return nil
	}
	tem := strings.Contains(strings.Join(jobs, " "), "windows")
	var fora []string
	for _, r := range rs {
		if r.Pilha != ".NET" || r.SoLinux {
			fora = append(fora, r.Nome())
		}
	}
	if len(fora) == 0 && tem {
		return nil
	}
	return []string{"Windows: a esteira roda no Windows as suítes .NET (o runner Windows do GitLab traz o .NET; confira se a versão que o projeto usa está instalada nele). Ficam só no Linux: " +
		strings.Join(fora, ", ") + ". Para rodá-las também no Windows, use um runner Windows próprio com essas ferramentas."}
}

var (
	reCaminhoProj = regexp.MustCompile(`"([^"]+\.(?:cs|fs|vb)proj)"`)
	reAlvoNet     = regexp.MustCompile(`<TargetFrameworks?>\s*([^<]+)</`)
	reVersaoNet   = regexp.MustCompile(`net(\d+)\.0`)
)

// imagemDotnet: a imagem do SDK traz só o runtime da própria versão; o teste roda na versão que o
// projeto declara (TargetFramework). Sem projeto identificável (solução inteira), a maior declarada.
func imagemDotnet(ra repoArqs, r Receita) string {
	var projs []string
	for _, ps := range passosDe(r) {
		for _, m := range reCaminhoProj.FindAllStringSubmatch(ps.Corpo, -1) {
			projs = append(projs, m[1])
		}
	}
	if len(projs) == 0 {
		for _, p := range ra.lista {
			if strings.HasSuffix(p, "proj") && !ignorar.MatchString(p) {
				projs = append(projs, p)
			}
		}
	}
	maior := 0
	for _, p := range projs {
		if m := reAlvoNet.FindStringSubmatch(ra.ler(p)); m != nil {
			for _, v := range reVersaoNet.FindAllStringSubmatch(m[1], -1) {
				n := 0
				_, _ = fmt.Sscanf(v[1], "%d", &n)
				if n > maior {
					maior = n
				}
			}
		}
	}
	if maior < 6 {
		maior = 10
	}
	return fmt.Sprintf("mcr.microsoft.com/dotnet/sdk:%d.0", maior)
}
