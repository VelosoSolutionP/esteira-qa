package fabrica

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// repositório com .NET (um projeto com Testcontainers), Node, Flutter e um Dockerfile que copia da raiz
func repoMisto(t *testing.T) repoArqs {
	return repo(t, map[string]string{
		"App.sln":                 "",
		"tests/Unit/Unit.csproj":  `<Project><PropertyGroup><TargetFramework>net8.0</TargetFramework></PropertyGroup><ItemGroup><PackageReference Include="xunit" /><PackageReference Include="Microsoft.NET.Test.Sdk" /></ItemGroup></Project>`,
		"tests/Int/Int.csproj":    `<Project><ItemGroup><PackageReference Include="xunit" /><PackageReference Include="Testcontainers.PostgreSql" /></ItemGroup></Project>`,
		"web/package.json":        `{"scripts":{"test":"vitest run"},"devDependencies":{"vitest":"3"}}`,
		"web/package-lock.json":   "{}",
		"web/src/a.test.ts":       "",
		"mobile/pubspec.yaml":     "name: m\ndependencies:\n  flutter:\n    sdk: flutter\n",
		"mobile/test/a_test.dart": "",
		"infra/api.Dockerfile":    "FROM x\nCOPY src/ /app\n",
		"src/Api/Api.csproj":      "<Project/>",
	})
}

func pedido(pl string) Pedido {
	return Pedido{Repo: "grupo/app", EqaCommit: "abc", PeCommit: "def", PeRepo: "dono/pe", Ambientes: []string{"dev", "hml", "main"},
		Sistemas: []string{"linux", "windows"}, Plataforma: pl}
}

// yamlValido: confere com o PyYAML quando existe (o YAML gerado é texto; erro de indentação passaria calado).
func yamlValido(t *testing.T, yml string) {
	t.Helper()
	py, err := exec.LookPath("python3")
	if err != nil || exec.Command(py, "-c", "import yaml").Run() != nil {
		t.Skip("python3 com PyYAML indisponível")
	}
	f := filepath.Join(t.TempDir(), "ci.yml")
	if err := os.WriteFile(f, []byte(yml), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(py, "-c", "import sys,yaml; yaml.safe_load(open(sys.argv[1]))", f).CombinedOutput() // #nosec G204 -- teste
	if err != nil {
		t.Fatalf("YAML inválido: %s\n%s", out, yml)
	}
}

func TestGitLabMesmaRegua(t *testing.T) {
	a := repoMisto(t)
	rs := detectarReceitas(a)
	e := &Esteira{Repo: "grupo/app"}
	ci := gerarGitLab(e, pedido(GitLab), rs, a)
	yamlValido(t, ci)
	jobs := strings.Join(jobsTopo(ci), ",")
	for _, j := range []string{"testes-linux-1", "testes-windows-", "seguranca", "imagem-1", "promocao", "portao-qa", "esteira-ok"} {
		if !strings.Contains(jobs, j) {
			t.Errorf("falta o job %s: %s", j, jobs)
		}
	}
	for _, quer := range []string{
		"tags: [saas-windows-medium-amd64]", "image: mcr.microsoft.com/dotnet/sdk:8.0", "image: mcr.microsoft.com/dotnet/sdk:10.0",
		"services: [docker:27-dind]", "TESTCONTAINERS_HOST_OVERRIDE: docker", "image: node:22", "ghcr.io/cirruslabs/flutter:stable",
		"-f infra/api.Dockerfile .", "--ignore-unfixed", "eqa portao --formato gitlab", "pe esteira conferir --ambientes \"$amb\" --formato gitlab",
		"optional: true", "for so in linux windows; do", "EQA_COMMIT: abc", "PE_COMMIT: def",
	} {
		if !strings.Contains(ci, quer) {
			t.Errorf("falta %q", quer)
		}
	}
	// a suíte com Testcontainers não vai para o Windows
	if strings.Count(ci, "tags: [saas-windows-medium-amd64]") != 1 {
		t.Errorf("só a suíte .NET sem contêiner roda no Windows:\n%s", ci)
	}
	if av := avisosWindows(pedido(GitLab), rs, jobsTopo(ci)); len(av) == 0 || !strings.Contains(av[0], "vitest") {
		t.Errorf("aviso do Windows: %v", av)
	}
}

func TestAzureMesmaRegua(t *testing.T) {
	a := repoMisto(t)
	rs := detectarReceitas(a)
	ci := gerarAzure(&Esteira{Repo: "grupo/app"}, pedido(Azure), rs, a)
	yamlValido(t, ci)
	if jobs := strings.Join(jobsAzure(ci), ","); jobs != "testes,testes_conteiner,seguranca,imagem_1,promocao,portao_qa,esteira_ok" {
		t.Errorf("jobs: %s", jobs)
	}
	for _, quer := range []string{
		"        linux:\n          so: linux\n          imagem: ubuntu-latest\n        windows:\n          so: windows\n          imagem: windows-latest\n",
		"task: UseDotNet@2", "task: NodeTool@0", "container: ghcr.io/cirruslabs/flutter:stable",
		"condition: and(succeededOrFailed(), eq(variables['Agent.OS'], 'Linux'))", // Testcontainers só no Linux
		"for so in linux windows conteiner; do", "eqa portao --formato azure", "--formato azure",
		"in(dependencies.promocao.result, 'Succeeded', 'Skipped')", "eq(dependencies.portao_qa.result, 'Succeeded')",
		"-f infra/api.Dockerfile .",
	} {
		if !strings.Contains(ci, quer) {
			t.Errorf("falta %q", quer)
		}
	}
}

func TestPassosDeVoltaAoComando(t *testing.T) {
	r := Receita{passos: passo("Testes X", "web", "npm ci\nnpx vitest run", true)}
	ps := passosDe(r)
	if len(ps) != 1 || ps[0].Dir != "web" || !ps[0].SoLinux || ps[0].Corpo != "npm ci\nnpx vitest run" || ps[0].Nome != "Testes X" {
		t.Errorf("%+v", ps)
	}
}
