package fabrica

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
)

// Ações de linguagem fixadas por SHA (tag entre parênteses).
const (
	acaoNode    = "actions/setup-node@949feb2413d6458794dcd2491c4babbbce0c15c1 # v7.1.0"
	acaoPython  = "actions/setup-python@6d4fd22b20465ccc0f7354476588e8df7c9ca0e0 # v7.1.0"
	acaoJava    = "actions/setup-java@d1374f8ac74474200d16ef8ecee22c7ae7a51880 # v6.3.0"
	acaoPHP     = "shivammathur/setup-php@eb7c497e18156a6bbabfef1d3a82760b9eda3962 # 2.40.0"
	acaoRuby    = "ruby/setup-ruby@7eaac3fe3108dfb746bef3a3c1a21344d57923c7 # v1.348.0"
	acaoFlutter = "subosito/flutter-action@1a449444c387b1966244ae4d4f8c696479add0b2 # v2.23.0"
	acaoDart    = "dart-lang/setup-dart@2286a0c042b44434fe26d292bbce8d34f7ec662b # v1.8.2"
	acaoBaixar  = "actions/download-artifact@9000827ccba6bdab643e8b6fd33ac0654aef8333 # v8.0.2"
)

// Receita: como uma parte do repositório roda os testes e em que formato o eqa lê o resultado.
type Receita struct {
	Pilha   string `json:"pilha"`   // Go, .NET, Node, Python, Java, PHP, Ruby, Rust, Dart, Flutter, Make
	Ferram  string `json:"ferram"`  // vitest, jest, pytest, maven...
	Dir     string `json:"dir"`     // pasta relativa ("." = raiz)
	Formato string `json:"formato"` // formato do eqa importar
	SoLinux bool   `json:"soLinux"` // ex.: make test
	setup   string // chave do passo de preparação (dedup)
	passos  string // YAML dos passos (indentação de 6)
	glob    string // arquivos do resultado, relativos à pasta de resultados
}

func (r Receita) Nome() string {
	n := r.Pilha
	if r.Ferram != "" {
		n += " · " + r.Ferram
	}
	if r.Dir != "." {
		n += " (" + r.Dir + ")"
	}
	return n
}

var ignorar = regexp.MustCompile(`(^|/)(node_modules|vendor|testdata|exemplos|examples|fixtures|dist|build|target|\.git|\.github|third_party|bin|obj)/`)

type repoArqs struct {
	raiz  *os.Root
	lista []string
	tem   map[string]bool
}

func (a repoArqs) ler(p string) string {
	f, err := a.raiz.Open(p)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	b, _ := io.ReadAll(io.LimitReader(f, 1<<20))
	return string(b)
}

// dirsCom: pastas (mais rasas primeiro) que têm um arquivo com esse nome-base, fora das ignoradas.
func (a repoArqs) dirsCom(nomes ...string) []string {
	vistos := map[string]bool{}
	var out []string
	for _, p := range a.lista {
		if ignorar.MatchString(p) {
			continue
		}
		for _, n := range nomes {
			if path.Base(p) == n && !vistos[path.Dir(p)] {
				vistos[path.Dir(p)] = true
				out = append(out, path.Dir(p))
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if di, dj := strings.Count(out[i], "/"), strings.Count(out[j], "/"); di != dj {
			return di < dj
		}
		return out[i] < out[j]
	})
	return out
}

// algum: existe arquivo dentro de dir que satisfaz f?
func (a repoArqs) algum(dir string, f func(p string) bool) bool {
	pre := dir + "/"
	if dir == "." {
		pre = ""
	}
	for _, p := range a.lista {
		if strings.HasPrefix(p, pre) && !ignorar.MatchString(p) && f(p) {
			return true
		}
	}
	return false
}

func junta(dir, arq string) string {
	if dir == "." {
		return arq
	}
	return dir + "/" + arq
}

// raso: só pastas que não estão dentro de outra já escolhida (monorepo: pega cada projeto uma vez).
func raso(dirs []string, max int) []string {
	var out []string
	for _, d := range dirs {
		dentro := false
		for _, o := range out {
			if o == "." || strings.HasPrefix(d, o+"/") {
				dentro = true
			}
		}
		if !dentro {
			out = append(out, d)
		}
		if len(out) == max {
			break
		}
	}
	return out
}

func passo(nome, dir, corpo string, soLinux bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "      - name: %s\n", nome)
	if soLinux {
		b.WriteString("        if: runner.os == 'Linux'\n")
	}
	if dir != "." {
		fmt.Fprintf(&b, "        working-directory: %s\n", dir)
	}
	b.WriteString("        run: |\n")
	for _, l := range strings.Split(strings.TrimRight(corpo, "\n"), "\n") {
		b.WriteString("          " + l + "\n")
	}
	return b.String()
}

// comando: suíte sem relatório padrão vira um caso só (passou/falhou) com o log como evidência.
func comando(id, nome, cmd string) string {
	return fmt.Sprintf(`set +e
%s 2>&1 | tee "$RES/%s.log"
codigo=${PIPESTATUS[0]}
printf '{"nome":"%%s","codigo":%%d,"log":"%s.log"}\n' %q "$codigo" > "$RES/%s.json"
`, cmd, id, id, nome, id)
}

func detectarReceitas(a repoArqs) []Receita {
	var rs []Receita
	n := 0
	id := func(p string) string { n++; return fmt.Sprintf("%s-%d", p, n) }

	// Go
	for _, d := range a.dirsCom("go.mod") {
		if !a.algum(d, func(p string) bool { return strings.HasSuffix(p, "_test.go") }) {
			continue
		}
		i := id("go")
		rs = append(rs, Receita{Pilha: "Go", Ferram: "go test", Dir: d, Formato: "gotest", setup: "go", glob: i + ".json",
			passos: passo("Testes Go ("+d+")", d, fmt.Sprintf(`go test -json -count=1 ./... > "$RES/%s.json" || true`, i), false)})
		if len(rs) >= 6 {
			break
		}
	}

	// .NET: solução na pasta mais rasa; sem solução, cada projeto de teste
	var alvosNet []string
	for _, p := range a.lista {
		if !ignorar.MatchString(p) && (strings.HasSuffix(p, ".sln") || strings.HasSuffix(p, ".slnx")) {
			alvosNet = append(alvosNet, p)
		}
	}
	sort.Slice(alvosNet, func(i, j int) bool { return strings.Count(alvosNet[i], "/") < strings.Count(alvosNet[j], "/") })
	if len(alvosNet) > 1 {
		alvosNet = alvosNet[:1]
	}
	if len(alvosNet) == 0 {
		for _, p := range a.lista {
			if strings.HasSuffix(p, ".csproj") || strings.HasSuffix(p, ".fsproj") || strings.HasSuffix(p, ".vbproj") {
				c := a.ler(p)
				if strings.Contains(c, "Microsoft.NET.Test.Sdk") || strings.Contains(c, "xunit") || strings.Contains(c, "NUnit") ||
					strings.Contains(c, "MSTest") || strings.Contains(c, "TUnit") {
					alvosNet = append(alvosNet, p)
				}
			}
		}
	}
	temTesteNet := a.algum(".", func(p string) bool {
		if !strings.HasSuffix(p, "proj") {
			return false
		}
		c := a.ler(p)
		return strings.Contains(c, "Microsoft.NET.Test.Sdk") || strings.Contains(c, "xunit") || strings.Contains(c, "NUnit") ||
			strings.Contains(c, "MSTest") || strings.Contains(c, "TUnit")
	})
	// Testcontainers sobe contêiner Linux: no Windows e no macOS do GitHub não roda. Com algum projeto
	// assim, cada projeto de teste vira uma suíte, e os de contêiner ficam só no Linux.
	var projTeste []string
	comConteiner := map[string]bool{}
	banco := map[string][]string{} // projeto -> porta, base, usuário, senha do PostgreSQL de teste
	for _, p := range a.lista {
		if strings.HasSuffix(p, ".csproj") || strings.HasSuffix(p, ".fsproj") || strings.HasSuffix(p, ".vbproj") {
			c := a.ler(p)
			if strings.Contains(c, "Microsoft.NET.Test.Sdk") || strings.Contains(c, "xunit") || strings.Contains(c, "NUnit") ||
				strings.Contains(c, "MSTest") || strings.Contains(c, "TUnit") {
				projTeste = append(projTeste, p)
				if strings.Contains(strings.ToLower(c), "testcontainers") {
					comConteiner[p] = true
				} else if m := a.conexaoPg(path.Dir(p)); m != nil {
					banco[p] = m
				}
			}
		}
	}
	if temTesteNet && len(comConteiner)+len(banco) > 0 {
		sort.Strings(projTeste)
		mtp := strings.Contains(a.ler("global.json"), "Microsoft.Testing.Platform")
		for _, alvo := range projTeste {
			i := id("trx")
			cmd := fmt.Sprintf(`dotnet test %q --logger trx --results-directory "$RES/%s" || true`, alvo, i)
			if mtp {
				cmd = fmt.Sprintf(`dotnet test --project %q --report-trx --results-directory "$RES/%s" || true`, alvo, i)
			}
			so := comConteiner[alvo]
			ferram := "dotnet test · " + strings.TrimSuffix(path.Base(alvo), path.Ext(alvo))
			if so {
				ferram += " (Testcontainers: só Linux)"
			}
			if pg := banco[alvo]; pg != nil {
				// o teste espera um PostgreSQL no endereço fixo do código: a esteira sobe um igual (só Linux tem Docker)
				so = true
				ferram += " (PostgreSQL de teste: só Linux)"
				cmd = bancoPg(i, pg) + cmd
			}
			rs = append(rs, Receita{Pilha: ".NET", Ferram: ferram, Dir: ".", Formato: "trx", setup: "dotnet", glob: i + "/**/*.trx", SoLinux: so,
				passos: passo("Testes .NET ("+alvo+")", ".", cmd, so)})
		}
		temTesteNet = false
	}
	if temTesteNet {
		mtp := strings.Contains(a.ler("global.json"), "Microsoft.Testing.Platform")
		for _, alvo := range alvosNet {
			i := id("trx")
			cmd := fmt.Sprintf(`dotnet test %q --logger trx --results-directory "$RES/%s" || true`, alvo, i)
			if mtp {
				cmd = fmt.Sprintf(`dotnet test --project %q --report-trx --results-directory "$RES/%s" || dotnet test --solution %q --report-trx --results-directory "$RES/%s" || true`, alvo, i, alvo, i)
			}
			rs = append(rs, Receita{Pilha: ".NET", Ferram: "dotnet test", Dir: ".", Formato: "trx", setup: "dotnet", glob: i + "/**/*.trx",
				passos: passo("Testes .NET ("+alvo+")", ".", cmd, false)})
		}
	}

	// Node / TypeScript
	instalados := map[string]bool{}
	for _, d := range raso(a.dirsCom("package.json"), 8) {
		var pj struct {
			Scripts map[string]string `json:"scripts"`
			Deps    map[string]string `json:"dependencies"`
			DevDeps map[string]string `json:"devDependencies"`
		}
		_ = json.Unmarshal([]byte(a.ler(junta(d, "package.json"))), &pj)
		deps := map[string]bool{}
		for k := range pj.Deps {
			deps[k] = true
		}
		for k := range pj.DevDeps {
			deps[k] = true
		}
		script := pj.Scripts["test"]
		if strings.Contains(script, "no test specified") {
			script = ""
		}
		tem := func(s string) bool { return deps[s] || strings.Contains(script, s) }
		if script == "" && !tem("vitest") && !tem("jest") && !tem("mocha") {
			if !tem("@playwright/test") {
				continue
			}
		}
		inst, raizInst := instalacaoNode(a, d)
		var pre string
		if !instalados[raizInst] {
			instalados[raizInst] = true
			pre = passo("Dependências Node ("+raizInst+")", raizInst, inst, false)
		}
		i := id("node")
		r := Receita{Pilha: "Node", Dir: d, setup: "node"}
		switch {
		case tem("vitest"):
			r.Ferram, r.Formato, r.glob = "vitest", "jest", i+".json"
			r.passos = passo("Testes Node · vitest ("+d+")", d, fmt.Sprintf(`npx vitest run --reporter=default --reporter=json --outputFile.json="$RES/%s.json" || true`, i), false)
		case tem("jest") || strings.Contains(script, "react-scripts test"):
			r.Ferram, r.Formato, r.glob = "jest", "jest", i+".json"
			cmd := fmt.Sprintf(`npx jest --ci --json --outputFile="$RES/%s.json" || true`, i)
			if strings.Contains(script, "react-scripts test") {
				cmd = fmt.Sprintf(`npx react-scripts test --watchAll=false --json --outputFile="$RES/%s.json" || true`, i)
			}
			r.passos = passo("Testes Node · jest ("+d+")", d, cmd, false)
		case tem("mocha"):
			r.Ferram, r.Formato, r.glob = "mocha", "junit", i+".xml"
			r.passos = passo("Testes Node · mocha ("+d+")", d, fmt.Sprintf(`npx mocha --reporter xunit --reporter-option output="$RES/%s.xml" || true`, i), false)
		case strings.Contains(script, "node --test"):
			r.Ferram, r.Formato, r.glob = "node:test", "junit", i+".xml"
			r.passos = passo("Testes Node · node:test ("+d+")", d, fmt.Sprintf(`node --test --test-timeout=120000 --test-reporter=spec --test-reporter-destination=stdout --test-reporter=junit --test-reporter-destination="$RES/%s.xml" || true`, i), false)
		case script != "" && !strings.Contains(script, "playwright"):
			cmd := "npm test"
			if strings.Contains(script, "ng test") {
				cmd = "npx ng test --watch=false --browsers=ChromeHeadless"
			}
			r.Ferram, r.Formato, r.glob = cmd, "comando", i+".json"
			r.passos = passo("Testes Node · "+cmd+" ("+d+")", d, comando(i, cmd+" ("+d+")", cmd), false)
		}
		if r.passos != "" {
			r.passos = pre + r.passos
			rs = append(rs, r)
			pre = ""
		}
		if tem("@playwright/test") {
			j := id("pw")
			rs = append(rs, Receita{Pilha: "Node", Ferram: "playwright", Dir: d, Formato: "playwright", setup: "node", glob: j + ".json",
				passos: pre + passo("E2E · playwright ("+d+")", d, fmt.Sprintf(`npx playwright install --with-deps
PLAYWRIGHT_JSON_OUTPUT_NAME="$RES/%s.json" npx playwright test --reporter=json || true`, j), false)})
		}
	}

	// Python
	marcaPy := a.tem["pyproject.toml"] || a.tem["setup.py"] || a.tem["setup.cfg"] || a.tem["Pipfile"] || a.dirsCom("requirements.txt") != nil
	testePy := a.algum(".", func(p string) bool {
		b := path.Base(p)
		return strings.HasSuffix(b, ".py") && (strings.HasPrefix(b, "test_") || strings.HasSuffix(b, "_test.py"))
	})
	if marcaPy && testePy {
		i := id("py")
		inst := "python -m pip install -U pip pytest\n"
		switch {
		case a.tem["uv.lock"]:
			inst = "python -m pip install uv\nuv sync --all-extras --dev\nuv pip install pytest\n"
		case a.tem["poetry.lock"]:
			inst = "python -m pip install poetry\npoetry install --no-interaction --all-extras\npoetry run pip install pytest\n"
		default:
			for _, f := range []string{"requirements.txt", "requirements-dev.txt", "requirements-test.txt", "requirements_dev.txt", "dev-requirements.txt"} {
				if a.tem[f] {
					inst += "pip install -r " + f + "\n"
				}
			}
			if a.tem["pyproject.toml"] || a.tem["setup.py"] {
				inst += `pip install -e ".[test]" || pip install -e ".[dev]" || pip install -e . || true` + "\n"
			}
		}
		rodar := "python -m pytest"
		if a.tem["uv.lock"] {
			rodar = "uv run pytest"
		} else if a.tem["poetry.lock"] {
			rodar = "poetry run pytest"
		}
		rs = append(rs, Receita{Pilha: "Python", Ferram: "pytest", Dir: ".", Formato: "junit", setup: "python", glob: i + ".xml",
			passos: passo("Dependências Python", ".", inst, false) +
				passo("Testes Python · pytest", ".", fmt.Sprintf(`%s --junitxml="$RES/%s.xml" || true`, rodar, i), false)})
	}

	// Java / Kotlin: Maven
	for _, d := range raso(a.dirsCom("pom.xml"), 3) {
		i := id("java")
		mvn := "mvn"
		if a.tem[junta(d, "mvnw")] {
			mvn = "chmod +x mvnw && ./mvnw"
		}
		rs = append(rs, Receita{Pilha: "Java", Ferram: "maven", Dir: d, Formato: "junit", setup: "java:" + versaoJava(a.ler(junta(d, "pom.xml")), "21"), glob: i + "/*.xml",
			passos: passo("Testes Java · maven ("+d+")", d, fmt.Sprintf(`%s -B -ntp test -Dmaven.test.failure.ignore=true || true
mkdir -p "$RES/%s"
find . -path '*target/surefire-reports/TEST-*.xml' -exec cp {} "$RES/%s/" \;`, mvn, i, i), false)})
	}
	// Gradle (Java, Kotlin, Android)
	for _, d := range raso(a.dirsCom("settings.gradle", "settings.gradle.kts", "build.gradle", "build.gradle.kts"), 3) {
		if dentroDeFlutter(a, d) {
			continue // android/ de um app Flutter: quem testa é o flutter test
		}
		i := id("gradle")
		build := a.ler(junta(d, "build.gradle")) + a.ler(junta(d, "build.gradle.kts")) + a.ler(junta(d, "app/build.gradle")) + a.ler(junta(d, "app/build.gradle.kts"))
		padrao := "21"
		if strings.Contains(build, "com.android") {
			padrao = "17"
		}
		g := "gradle"
		if a.tem[junta(d, "gradlew")] {
			g = "chmod +x gradlew && ./gradlew"
		}
		rs = append(rs, Receita{Pilha: "Java/Kotlin", Ferram: "gradle", Dir: d, Formato: "junit", setup: "java:" + versaoJava(build, padrao), glob: i + "/*.xml",
			passos: passo("Testes Gradle ("+d+")", d, fmt.Sprintf(`%s test --continue || true
mkdir -p "$RES/%s"
find . -path '*build/test-results/*' -name 'TEST-*.xml' -exec cp {} "$RES/%s/" \;`, g, i, i), false)})
	}

	// PHP
	for _, d := range raso(a.dirsCom("composer.json"), 3) {
		c := a.ler(junta(d, "composer.json"))
		if !strings.Contains(c, "phpunit") && !strings.Contains(c, "pestphp") {
			continue
		}
		i := id("php")
		rs = append(rs, Receita{Pilha: "PHP", Ferram: "phpunit/pest", Dir: d, Formato: "junit", setup: "php:" + versaoPHP(c), glob: i + ".xml",
			passos: passo("Testes PHP ("+d+")", d, fmt.Sprintf(`composer install --no-interaction --no-progress --prefer-dist
if [ -f .env.example ] && [ ! -f .env ]; then cp .env.example .env; php artisan key:generate 2>/dev/null || true; fi
if [ -f vendor/bin/pest ]; then php vendor/bin/pest --log-junit "$RES/%s.xml" || true
else php vendor/bin/phpunit --log-junit "$RES/%s.xml" || true; fi`, i, i), false)})
	}

	// Ruby
	for _, d := range raso(a.dirsCom("Gemfile"), 2) {
		lock := a.ler(junta(d, "Gemfile.lock")) + a.ler(junta(d, "Gemfile"))
		i := id("rb")
		r := Receita{Pilha: "Ruby", Dir: d, setup: "ruby:" + d}
		if a.tem[junta(d, ".ruby-version")] || a.tem[junta(d, ".tool-versions")] {
			r.setup += ":arquivo"
		}
		switch {
		case strings.Contains(lock, "rspec"):
			r.Ferram, r.Formato, r.glob = "rspec", "rspec", i+".json"
			r.passos = passo("Testes Ruby · rspec ("+d+")", d, fmt.Sprintf(`bundle exec rspec --format progress --format json --out "$RES/%s.json" || true`, i), false)
		case a.tem[junta(d, "Rakefile")]:
			r.Ferram, r.Formato, r.glob = "rake test", "comando", i+".json"
			r.passos = passo("Testes Ruby · rake test ("+d+")", d, comando(i, "rake test ("+d+")", "bundle exec rake test"), false)
		default:
			continue
		}
		rs = append(rs, r)
	}

	// Rust
	for _, d := range raso(a.dirsCom("Cargo.toml"), 2) {
		i := id("rust")
		rs = append(rs, Receita{Pilha: "Rust", Ferram: "cargo test", Dir: d, Formato: "cargo", setup: "rust", glob: i + ".txt",
			passos: passo("Testes Rust ("+d+")", d, fmt.Sprintf(`cargo test --no-fail-fast 2>&1 | tee "$RES/%s.txt" || true`, i), false)})
	}

	// Dart / Flutter
	for _, d := range raso(a.dirsCom("pubspec.yaml"), 4) {
		if !a.algum(d, func(p string) bool { return strings.HasSuffix(p, "_test.dart") }) {
			continue
		}
		i := id("dart")
		if strings.Contains(a.ler(junta(d, "pubspec.yaml")), "sdk: flutter") {
			rs = append(rs, Receita{Pilha: "Flutter", Ferram: "flutter test", Dir: d, Formato: "dart", setup: "flutter", glob: i + ".json",
				passos: passo("Testes Flutter ("+d+")", d, fmt.Sprintf(`flutter pub get
flutter test --machine > "$RES/%s.json" || true`, i), false)})
		} else {
			rs = append(rs, Receita{Pilha: "Dart", Ferram: "dart test", Dir: d, Formato: "dart", setup: "dart", glob: i + ".json",
				passos: passo("Testes Dart ("+d+")", d, fmt.Sprintf(`dart pub get
dart test --reporter json > "$RES/%s.json" || true`, i), false)})
		}
	}

	// Último recurso: make test (só Linux)
	if len(rs) == 0 && regexp.MustCompile(`(?m)^test:`).MatchString(a.ler("Makefile")) {
		i := id("cmd")
		rs = append(rs, Receita{Pilha: "Make", Ferram: "make test", Dir: ".", Formato: "comando", SoLinux: true, glob: i + ".json",
			passos: passo("Testes · make test", ".", comando(i, "make test", "make test"), true)})
	}
	return rs
}

var (
	reJava = regexp.MustCompile(`(?:<maven\.compiler\.(?:release|source)>|<java\.version>|<release>|JavaVersion\.VERSION_|jvmToolchain\(|JavaLanguageVersion\.of\()\s*(?:1\.)?(\d{1,2})`)
	rePHP  = regexp.MustCompile(`"php"\s*:\s*"[^"0-9]*(\d+\.\d+)`)
)

func versaoJava(s, padrao string) string {
	if m := reJava.FindStringSubmatch(s); m != nil {
		switch v := m[1]; v {
		case "8", "11", "17", "21", "25":
			return v
		}
	}
	return padrao
}

func versaoPHP(s string) string {
	if m := rePHP.FindStringSubmatch(s); m != nil && strings.HasPrefix(m[1], "8.") {
		return m[1]
	}
	return "8.3"
}

// preparos: passos de instalação das linguagens, um por chave.
func preparos(rs []Receita, a repoArqs) string {
	var b strings.Builder
	feito := map[string]bool{}
	for _, r := range rs {
		k := r.setup
		if k == "" || feito[k] {
			continue
		}
		feito[k] = true
		parte := strings.SplitN(k, ":", 3)
		switch parte[0] {
		case "go":
			fmt.Fprintf(&b, "      - uses: %s\n        with:\n          go-version: stable\n          cache: false\n", acaoGo)
		case "dotnet":
			if a.tem["global.json"] {
				fmt.Fprintf(&b, "      - uses: %s\n        with:\n          global-json-file: global.json\n", acaoDotnet)
			} else {
				fmt.Fprintf(&b, "      - uses: %s\n        with:\n          dotnet-version: |\n            8.0.x\n            9.0.x\n            10.0.x\n", acaoDotnet)
			}
		case "node":
			switch {
			case a.tem[".nvmrc"]:
				fmt.Fprintf(&b, "      - uses: %s\n        with:\n          node-version-file: .nvmrc\n", acaoNode)
			case a.tem[".node-version"]:
				fmt.Fprintf(&b, "      - uses: %s\n        with:\n          node-version-file: .node-version\n", acaoNode)
			default:
				fmt.Fprintf(&b, "      - uses: %s\n        with:\n          node-version: \"22\"\n", acaoNode)
			}
		case "python":
			if a.tem[".python-version"] {
				fmt.Fprintf(&b, "      - uses: %s\n        with:\n          python-version-file: .python-version\n", acaoPython)
			} else {
				fmt.Fprintf(&b, "      - uses: %s\n        with:\n          python-version: \"3.12\"\n", acaoPython)
			}
		case "java":
			fmt.Fprintf(&b, "      - uses: %s\n        with:\n          distribution: temurin\n          java-version: \"%s\"\n", acaoJava, parte[1])
		case "php":
			fmt.Fprintf(&b, "      - uses: %s\n        with:\n          php-version: \"%s\"\n          tools: composer\n", acaoPHP, parte[1])
		case "ruby":
			fmt.Fprintf(&b, "      - uses: %s\n        with:\n          bundler-cache: true\n", acaoRuby)
			if parte[1] != "." {
				fmt.Fprintf(&b, "          working-directory: %s\n", parte[1])
			}
			if len(parte) < 3 {
				b.WriteString("          ruby-version: \"3.3\"\n")
			}
		case "flutter":
			fmt.Fprintf(&b, "      - uses: %s\n        with:\n          channel: stable\n          cache: true\n", acaoFlutter)
		case "dart":
			fmt.Fprintf(&b, "      - uses: %s\n", acaoDart)
		}
	}
	return b.String()
}

// instalacaoNode: lockfile na própria pasta ou subindo até a raiz (workspaces de monorepo).
func instalacaoNode(a repoArqs, d string) (cmd, dir string) {
	for dd := d; ; dd = path.Dir(dd) {
		switch {
		case a.tem[junta(dd, "pnpm-lock.yaml")]:
			return "corepack enable && pnpm install --frozen-lockfile", dd
		case a.tem[junta(dd, "yarn.lock")]:
			return "corepack enable && (yarn install --immutable || yarn install --frozen-lockfile)", dd
		case a.tem[junta(dd, "package-lock.json")], a.tem[junta(dd, "npm-shrinkwrap.json")]:
			return "npm ci --no-audit --no-fund", dd
		}
		if dd == "." || dd == "/" {
			return "npm install --no-audit --no-fund", d
		}
	}
}

func dentroDeFlutter(a repoArqs, d string) bool {
	for dd := path.Dir(d); ; dd = path.Dir(dd) {
		if a.tem[junta(dd, "pubspec.yaml")] {
			return true
		}
		if dd == "." || dd == "/" {
			return false
		}
	}
}

// conexão PostgreSQL fixa nos testes (Host=127.0.0.1;Port=55432;Database=x;Username=u;Password=p)
var reConexaoPg = regexp.MustCompile(`Host=(?:127\.0\.0\.1|localhost);\s*Port=(\d{2,5});\s*Database=([\w-]+);\s*Username=([\w-]+);\s*Password=([^;"'\s]+)`)

// conexaoPg: a primeira conexão PostgreSQL local escrita nos testes da pasta (nil se não houver).
func (a repoArqs) conexaoPg(dir string) []string {
	for _, p := range a.lista {
		if !strings.HasSuffix(p, ".cs") && !strings.HasSuffix(p, ".json") {
			continue
		}
		if dir != "." && !strings.HasPrefix(p, dir+"/") {
			continue
		}
		if m := reConexaoPg.FindStringSubmatch(a.ler(p)); m != nil {
			return m[1:]
		}
	}
	return nil
}

// bancoPg: sobe o PostgreSQL que o teste espera e aguarda ele aceitar conexão TCP.
func bancoPg(nome string, pg []string) string {
	c := "pg-" + nome
	return fmt.Sprintf(`docker run -d --name %[1]s -p 127.0.0.1:%[2]s:5432 -e POSTGRES_DB=%[3]s -e POSTGRES_USER=%[4]s -e POSTGRES_PASSWORD=%[5]s postgres:17-alpine
for _ in $(seq 60); do docker exec %[1]s pg_isready -h 127.0.0.1 -U %[4]s -d %[3]s >/dev/null 2>&1 && break; sleep 1; done
`, c, pg[0], shellQ(pg[1]), shellQ(pg[2]), shellQ(pg[3]))
}
