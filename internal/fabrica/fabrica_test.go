package fabrica

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const baseZest = `# Gerado pelo ZEST Pipeline.
name: ci

on:
  push:
    branches: [main]
  pull_request:

permissions:
  contents: read

jobs:
  go:
    runs-on: ubuntu-latest
    steps:
      - run: go test ./...
  security:
    runs-on: ubuntu-latest
    steps:
      - run: trivy fs .
`

// repo monta um repositório de mentira em disco e devolve o índice que a fábrica usa.
func repo(t *testing.T, arqs map[string]string) repoArqs {
	t.Helper()
	dir := t.TempDir()
	tem := map[string]bool{}
	var lista []string
	for p, c := range arqs {
		f := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(f), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(c), 0o600); err != nil {
			t.Fatal(err)
		}
		tem[p] = true
		lista = append(lista, p)
	}
	sort.Strings(lista)
	raiz, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raiz.Close() })
	return repoArqs{raiz: raiz, lista: lista, tem: tem}
}

func nomes(rs []Receita) string {
	var out []string
	for _, r := range rs {
		out = append(out, r.Nome()+"="+r.Formato)
	}
	return strings.Join(out, " | ")
}

func TestDetectaTodasAsStacks(t *testing.T) {
	a := repo(t, map[string]string{
		"api/go.mod": "module x", "api/soma_test.go": "package x",
		"App.sln": "", "tests/App.Tests/App.Tests.csproj": `<PackageReference Include="Microsoft.NET.Test.Sdk" />`,
		"web/package.json": `{"scripts":{"test":"vitest"},"devDependencies":{"vitest":"3"}}`, "web/package-lock.json": "{}",
		"admin/package.json": `{"scripts":{"test":"jest"},"devDependencies":{"jest":"30"}}`,
		"e2e/package.json":   `{"devDependencies":{"@playwright/test":"1"}}`,
		"pyproject.toml":     "[project]", "tests/test_soma.py": "", "poetry.lock": "",
		"java/pom.xml":                "<maven.compiler.release>17</maven.compiler.release>",
		"android/settings.gradle.kts": "", "android/app/build.gradle.kts": `plugins { id("com.android.application") }`,
		"site/composer.json": `{"require":{"php":"^8.2"},"require-dev":{"phpunit/phpunit":"11"}}`,
		"loja/Gemfile":       "gem 'rails'", "loja/Gemfile.lock": "rspec-core (3.13)",
		"motor/Cargo.toml": "[package]",
		"app/pubspec.yaml": "dependencies:\n  flutter:\n    sdk: flutter", "app/test/w_test.dart": "",
		"node_modules/x/package.json": `{"scripts":{"test":"jest"}}`,
		"app/android/settings.gradle": "", "app/android/build.gradle": "",
	})
	rs := detectarReceitas(a)
	got := nomes(rs)
	for _, quer := range []string{
		"Go · go test (api)=gotest", ".NET · dotnet test=trx", "Node · vitest (web)=jest", "Node · jest (admin)=jest",
		"Node · playwright (e2e)=playwright", "Python · pytest=junit", "Java · maven (java)=junit", "Java/Kotlin · gradle (android)=junit",
		"PHP · phpunit/pest (site)=junit", "Ruby · rspec (loja)=rspec", "Rust · cargo test (motor)=cargo", "Flutter · flutter test (app)=dart",
	} {
		if !strings.Contains(got, quer) {
			t.Errorf("falta %q em:\n%s", quer, got)
		}
	}
	if strings.Contains(got, "app/android") {
		t.Error("android/ de app Flutter não é suíte Gradle própria")
	}
	if strings.Contains(got, "node_modules") {
		t.Error("não pode olhar dentro de node_modules")
	}
	prep := preparos(rs, a)
	for _, quer := range []string{`java-version: "17"`, `php-version: "8.2"`, "working-directory: loja", "channel: stable", "poetry"} {
		if !strings.Contains(prep+nomesPassos(rs), quer) {
			t.Errorf("preparo sem %q", quer)
		}
	}
}

func nomesPassos(rs []Receita) string {
	var b strings.Builder
	for _, r := range rs {
		b.WriteString(r.passos)
	}
	return b.String()
}

func TestRepositorioSemTesteNaoGanhaReceita(t *testing.T) {
	if rs := detectarReceitas(repo(t, map[string]string{"index.html": "<h1>oi</h1>", "package.json": `{"scripts":{"test":"echo \"Error: no test specified\" && exit 1"}}`})); len(rs) != 0 {
		t.Fatalf("site estático não tem teste: %s", nomes(rs))
	}
	if rs := detectarReceitas(repo(t, map[string]string{"Makefile": "build:\n\tgo build\ntest:\n\t./t.sh\n"})); len(rs) != 1 || !rs[0].SoLinux {
		t.Fatalf("make test deveria virar receita só de Linux: %s", nomes(rs))
	}
}

func TestCompletarMontaMatrizEPortao(t *testing.T) {
	a := repo(t, map[string]string{"go.mod": "module x", "x_test.go": "package x", "Makefile": "test:\n\tx\n"})
	rs := detectarReceitas(a)
	e := &Esteira{Repo: "dono/app", JobsZest: jobsDe(baseZest)}
	p := Pedido{EqaCommit: "abc", PeCommit: "def", PeRepo: "dono/pe", Ambientes: []string{"dev", "hml", "main"}, Sistemas: []string{"linux", "windows"}}
	ci := completar(baseZest, e, p, rs, a)

	if jobs := strings.Join(jobsDe(ci), ","); jobs != "go,security,promocao,testes,portao-qa,esteira-ok" {
		t.Errorf("jobs: %s", jobs)
	}
	for _, quer := range []string{
		"needs: [go, portao-qa, promocao, security, testes]",
		"          - so: linux\n            runner: ubuntu-latest\n          - so: windows\n            runner: windows-latest\n",
		"for so in linux windows; do", `imp gotest "$so" "$d/go-1.json"`, "EQA_COMMIT: abc", "ref: def",
		"on:\n  push:\n    branches: [dev, hml, main]\n  pull_request:\n    branches: [dev, hml, main]\n  workflow_dispatch:\n\npermissions:",
	} {
		if !strings.Contains(ci, quer) {
			t.Errorf("falta %q\n%s", quer, ci)
		}
	}
	if strings.Contains(ci, "branches: [main]\n") {
		t.Error("gatilho antigo do ZEST sobrou")
	}
}

func TestSemTesteNemZestAindaGeraEsteira(t *testing.T) {
	a := repo(t, map[string]string{"index.html": ""})
	e := &Esteira{Repo: "dono/site", JobsZest: jobsDe(baseMinima)}
	ci := completar(baseMinima, e, Pedido{EqaCommit: "abc", PeCommit: "def", PeRepo: "dono/pe", Ambientes: []string{"dev", "hml", "main"}, Sistemas: []string{"linux"}}, nil, a)
	if jobs := strings.Join(jobsDe(ci), ","); jobs != "promocao,portao-qa,esteira-ok" {
		t.Errorf("jobs: %s\n%s", jobs, ci)
	}
	if strings.Contains(ci, "needs: [testes]") || !strings.Contains(ci, "needs: [portao-qa, promocao]") {
		t.Errorf("sem testes não pode depender do job testes:\n%s", ci)
	}
}

func TestAjustaSaidaDoZest(t *testing.T) {
	zest := `jobs:
  node-ia:
    steps:
      - uses: actions/setup-node@x # v7
        with:
          node-version: "22"
          cache: npm
          cache-dependency-path: ia/package-lock.json
      - run: npm ci
  node-web:
    steps:
      - uses: actions/setup-node@x # v7
        with:
          node-version: "22"
          cache: npm
          cache-dependency-path: web/package-lock.json
  dotnet:
    steps:
      - uses: actions/setup-dotnet@x
        with:
          dotnet-version: 10.0.x
      - run: dotnet restore
      - run: dotnet build --no-restore -c Release
`
	arqs := map[string]bool{"web/package-lock.json": true, "back/Api/Api.csproj": true, "ia/package.json": true}
	got, notas := ajustarZest(zest, arqs, nil)
	if strings.Contains(got, "ia/package-lock.json") || !strings.Contains(got, "web/package-lock.json") {
		t.Errorf("cache errado:\n%s", got)
	}
	if !strings.Contains(got, "dotnet new sln -n esteira") || strings.Index(got, "dotnet new sln") > strings.Index(got, "dotnet restore") {
		t.Errorf("solução temporária ausente ou depois do restore:\n%s", got)
	}
	if len(notas) != 2 {
		t.Errorf("notas: %v", notas)
	}
	if got2, n := ajustarZest(zest, map[string]bool{"App.sln": true, "ia/package-lock.json": true, "web/package-lock.json": true}, nil); got2 != zest || len(n) != 0 {
		t.Errorf("com solução e lockfiles não deveria mexer: %v", n)
	}
}

func TestContextoDockerDoComposeEDosCopy(t *testing.T) {
	zest := "  img:\n    steps:\n      - name: Build da imagem\n        run: docker build -t x:1 -f infrastructure/docker/api.Dockerfile infrastructure/docker\n" +
		"  img2:\n    steps:\n      - name: Build da imagem\n        run: docker build -t y:1 -f deploy/web.Dockerfile deploy\n" +
		"  img3:\n    steps:\n      - name: Build da imagem\n        run: docker build -t z:1 -f web/Dockerfile web\n"
	arqs := map[string]bool{"docker-compose.yml": true, "infrastructure/docker/api.Dockerfile": true, "backend/src/A/A.csproj": true,
		"deploy/web.Dockerfile": true, "site/index.html": true, "web/Dockerfile": true, "web/package.json": true}
	conteudo := map[string]string{
		"docker-compose.yml":    "services:\n  api:\n    build:\n      context: .\n      dockerfile: infrastructure/docker/api.Dockerfile\n",
		"deploy/web.Dockerfile": "FROM nginx:alpine\nCOPY site/ /usr/share/nginx/html\nCOPY --from=build /x /y\n",
		"web/Dockerfile":        "FROM node:22\nCOPY package.json ./\n",
	}
	got, notas := ajustarContextoDocker(zest, arqs, func(a string) string { return conteudo[a] })
	for _, quer := range []string{"-f infrastructure/docker/api.Dockerfile .\n", "-f deploy/web.Dockerfile .\n", "-f web/Dockerfile web\n"} {
		if !strings.Contains(got, quer) {
			t.Errorf("faltou %q em:\n%s", quer, got)
		}
	}
	if len(notas) != 2 {
		t.Errorf("notas: %v", notas)
	}
}

func TestTestcontainersSoNoLinux(t *testing.T) {
	rs := detectarReceitas(repo(t, map[string]string{
		"backend/App.sln":                            "",
		"backend/tests/Unit/Unit.csproj":             `<Project><ItemGroup><PackageReference Include="xunit" /></ItemGroup></Project>`,
		"backend/tests/Integracao/Integracao.csproj": `<Project><ItemGroup><PackageReference Include="xunit" /><PackageReference Include="Testcontainers.PostgreSql" /></ItemGroup></Project>`,
	}))
	if len(rs) != 2 {
		t.Fatalf("receitas: %+v", rs)
	}
	for _, r := range rs {
		integ := strings.Contains(r.Ferram, "Integracao")
		if r.SoLinux != integ || (integ && !strings.Contains(r.passos, "runner.os == 'Linux'")) {
			t.Errorf("%s: SoLinux=%v\n%s", r.Ferram, r.SoLinux, r.passos)
		}
	}
}

func TestPrismaGenerate(t *testing.T) {
	base := "jobs:\n  node-backend:\n    name: Node backend\n    defaults:\n      run:\n        working-directory: backend\n    steps:\n      - name: Dependências\n        run: npm ci\n      - name: Build\n        run: npm run build\n\n  node-frontend:\n    defaults:\n      run:\n        working-directory: frontend\n    steps:\n      - name: Dependências\n        run: npm ci\n"
	arqs := map[string]bool{"backend/package.json": true, "backend/prisma/schema.prisma": true, "frontend/package.json": true}
	ler := func(p string) string {
		if p == "backend/package.json" {
			return `{"devDependencies":{"prisma":"^7"}}`
		}
		return `{}`
	}
	got, notas := prismaGenerate(base, nil, arqs, ler)
	if strings.Count(got, "npx prisma generate") != 1 || len(notas) != 1 || !strings.Contains(got, "node-frontend:") {
		t.Fatalf("prisma:\n%s\n%v", got, notas)
	}
	if strings.Index(got, "npx prisma generate") > strings.Index(got, "node-frontend") {
		t.Fatal("entrou no job errado")
	}
}
