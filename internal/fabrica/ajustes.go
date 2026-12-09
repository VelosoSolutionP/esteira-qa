package fabrica

import (
	"path"
	"regexp"
	"strings"
)

// ajustarZest corrige, com os arquivos reais do repositório, dois casos em que a saída do gerador
// do ZEST quebra: job .NET rodando na raiz sem solução nem projeto lá, e cache do setup-node
// apontando para um lockfile que não existe. Devolve o YAML e uma nota por ajuste feito.
func ajustarZest(base string, arquivos map[string]bool, ler func(string) string) (string, []string) {
	var notas []string

	// .NET: sem .sln/.slnx/.csproj na raiz, monta uma solução temporária com todos os projetos
	temNaRaiz := false
	for a := range arquivos {
		if !strings.Contains(a, "/") && (strings.HasSuffix(a, ".sln") || strings.HasSuffix(a, ".slnx") || strings.HasSuffix(a, "proj")) {
			temNaRaiz = true
		}
	}
	const restore = "      - run: dotnet restore\n"
	if !temNaRaiz && strings.Contains(base, restore) {
		base = strings.Replace(base, restore, `      - name: Solução da esteira (o repositório não tem uma na raiz)
        shell: bash
        run: |
          dotnet new sln -n esteira --force
          # um por um e na raiz da solução: em lote, o dotnet recusa pastas aninhadas (backend/src/...)
          git ls-files '*.csproj' '*.fsproj' '*.vbproj' | grep -vE '(^|/)(exemplos|examples|fixtures|testdata)/' | while read -r p; do
            dotnet sln esteira.sln* add --in-root "$p" || echo "::warning::não entrou na solução da esteira: $p"
          done
`+restore, 1)
		notas = append(notas, ".NET: o repositório não tem solução na raiz; a esteira monta uma (esteira.sln) com todos os projetos antes de compilar.")
	}

	// Trivy: só barra vulnerabilidade que tem versão corrigida. Sem correção publicada ("will_not_fix",
	// "affected") ninguém consegue resolver, e a esteira ficaria vermelha para sempre.
	if strings.Contains(base, "aquasec/trivy") && !strings.Contains(base, "--ignore-unfixed") {
		base = strings.ReplaceAll(base, "--severity HIGH,CRITICAL", "--severity HIGH,CRITICAL --ignore-unfixed")
		notas = append(notas, "Trivy: barra só vulnerabilidade alta ou crítica que já tem versão corrigida (--ignore-unfixed); as sem correção publicada não travam o merge.")
	}

	// Prisma: o client é gerado no build (não fica no repositório); sem ele o typecheck/build do job Node quebra
	base, notas = prismaGenerate(base, notas, arquivos, ler)

	// Node: cache-dependency-path para lockfile inexistente derruba o setup-node
	re := regexp.MustCompile(`(?m)^(\s+)cache: \S+\n\s+cache-dependency-path: (\S+)\n`)
	base = re.ReplaceAllStringFunc(base, func(m string) string {
		sub := re.FindStringSubmatch(m)
		if arquivos[path.Clean(sub[2])] {
			return m
		}
		notas = append(notas, "Node: sem "+sub[2]+" no repositório; o cache de dependências daquele job foi desligado.")
		return ""
	})
	// .NET: os testes rodam no job testes (Linux e Windows, com banco/contêiner quando o teste pede) e viram
	// evidência no portão; repetir aqui, sem esse preparo, só dá falso vermelho
	const testeNet = "      - name: Testes\n        run: dotnet test --no-build -c Release\n"
	if strings.Contains(base, testeNet) {
		base = strings.Replace(base, testeNet, "", 1)
		notas = append(notas, ".NET: o job de build só compila e audita; os testes rodam uma vez, no job testes, e contam no portão de QA.")
	}
	base, notas = npmSemLock(base, notas, arquivos)
	base, n := ajustarContextoDocker(base, arquivos, ler)
	return base, append(notas, n...)
}

var reDockerBuild = regexp.MustCompile(`(?m)^(\s+run: docker build .*-f )(\S+) (\S+)$`)

// ajustarContextoDocker: o ZEST usa a pasta do Dockerfile como contexto do build. Quando o projeto
// constrói de outro lugar (docker-compose com context, ou COPY de caminhos que só existem na raiz),
// o build quebra com "not found". Aqui o contexto vem do compose ou dos próprios COPY.
func ajustarContextoDocker(base string, arquivos map[string]bool, ler func(string) string) (string, []string) {
	if ler == nil {
		return base, nil
	}
	compose := contextosDoCompose(arquivos, ler)
	var notas []string
	base = reDockerBuild.ReplaceAllStringFunc(base, func(m string) string {
		sub := reDockerBuild.FindStringSubmatch(m)
		df, atual := path.Clean(sub[2]), path.Clean(sub[3])
		certo := atual
		if c, ok := compose[df]; ok {
			certo = c
		} else if fontes := fontesCopy(ler(df)); len(fontes) > 0 && !todasEm(atual, fontes, arquivos) && todasEm(".", fontes, arquivos) {
			certo = "."
		}
		if certo == atual {
			return m
		}
		notas = append(notas, "Imagem "+df+": o build usa "+certo+" como contexto (a pasta do Dockerfile não tem os arquivos que ele copia).")
		return sub[1] + sub[2] + " " + certo
	})
	return base, notas
}

// contextosDoCompose lê os docker-compose do repositório: Dockerfile (caminho no repo) → contexto.
func contextosDoCompose(arquivos map[string]bool, ler func(string) string) map[string]string {
	out := map[string]string{}
	for a := range arquivos {
		nome := path.Base(a)
		if !(strings.HasPrefix(nome, "docker-compose") || strings.HasPrefix(nome, "compose")) || !(strings.HasSuffix(nome, ".yml") || strings.HasSuffix(nome, ".yaml")) {
			continue
		}
		dir := path.Dir(a)
		ctx, df := "", ""
		fechar := func() {
			if ctx != "" && df != "" {
				out[path.Clean(path.Join(dir, ctx, df))] = path.Clean(path.Join(dir, ctx))
			}
			ctx, df = "", ""
		}
		for _, l := range strings.Split(ler(a), "\n") {
			t := strings.TrimSpace(l)
			switch {
			case strings.HasPrefix(t, "build:"):
				fechar()
				if v := strings.TrimSpace(strings.TrimPrefix(t, "build:")); v != "" && !strings.HasPrefix(v, "{") {
					ctx, df = strings.Trim(v, `"'`), "Dockerfile"
					fechar()
				}
			case strings.HasPrefix(t, "context:"):
				ctx = strings.Trim(strings.TrimSpace(strings.TrimPrefix(t, "context:")), `"'`)
			case strings.HasPrefix(t, "dockerfile:"):
				df = strings.Trim(strings.TrimSpace(strings.TrimPrefix(t, "dockerfile:")), `"'`)
			}
			if ctx != "" && df != "" {
				fechar()
			}
		}
	}
	return out
}

// fontesCopy devolve as origens dos COPY/ADD que vêm do contexto (sem --from, sem URL).
func fontesCopy(df string) []string {
	var out []string
	for _, l := range strings.Split(df, "\n") {
		campos := strings.Fields(l)
		if len(campos) < 3 || !(strings.EqualFold(campos[0], "COPY") || strings.EqualFold(campos[0], "ADD")) || strings.HasPrefix(campos[1], "[") {
			continue
		}
		var args []string
		do := false
		for _, c := range campos[1:] {
			if strings.HasPrefix(c, "--from") {
				do = true
			}
			if !strings.HasPrefix(c, "--") {
				args = append(args, c)
			}
		}
		if do || len(args) < 2 {
			continue
		}
		for _, f := range args[:len(args)-1] {
			if strings.Contains(f, "://") || strings.HasPrefix(f, "$") {
				continue
			}
			if i := strings.IndexAny(f, "*?["); i >= 0 {
				f = path.Dir(f[:i] + "x")
			}
			out = append(out, f)
		}
	}
	return out
}

// todasEm: cada origem existe (arquivo ou pasta) a partir de ctx.
func todasEm(ctx string, fontes []string, arquivos map[string]bool) bool {
	for _, f := range fontes {
		alvo := path.Clean(path.Join(ctx, f))
		if alvo == "." || arquivos[alvo] {
			continue
		}
		achou := false
		for a := range arquivos {
			if strings.HasPrefix(a, alvo+"/") {
				achou = true
				break
			}
		}
		if !achou {
			return false
		}
	}
	return true
}

var reJobNode = regexp.MustCompile(`(?m)^  ([a-z0-9-]+):\n`)

func prismaGenerate(base string, notas []string, arquivos map[string]bool, ler func(string) string) (string, []string) {
	const ci = "      - name: Dependências\n        run: npm ci\n"
	idx := reJobNode.FindAllStringIndex(base, -1)
	var b strings.Builder
	ultimo := 0
	for i, m := range idx {
		fim := len(base)
		if i+1 < len(idx) {
			fim = idx[i+1][0]
		}
		bloco := base[m[0]:fim]
		if !strings.Contains(bloco, ci) || strings.Contains(bloco, "prisma generate") {
			continue
		}
		dir := "."
		if w := regexp.MustCompile(`working-directory: (\S+)`).FindStringSubmatch(bloco); w != nil {
			dir = w[1]
		}
		pj := ler(path.Join(dir, "package.json"))
		if !strings.Contains(pj, `"prisma"`) && !strings.Contains(pj, `"@prisma/client"`) {
			continue
		}
		temSchema := false
		for a := range arquivos {
			if (dir == "." || strings.HasPrefix(a, dir+"/")) && strings.HasSuffix(a, ".prisma") {
				temSchema = true
			}
		}
		if !temSchema {
			continue
		}
		novo := strings.Replace(bloco, ci, ci+`      - name: Prisma (gera o client, como o build da imagem)
        run: npx prisma generate
        env:
          DATABASE_URL: postgresql://build:build@localhost:5432/build
`, 1)
		b.WriteString(base[ultimo:m[0]])
		b.WriteString(novo)
		ultimo = fim
		notas = append(notas, "Prisma em "+dir+": a esteira gera o client antes dos testes e do build (ele não fica no repositório).")
	}
	b.WriteString(base[ultimo:])
	return b.String(), notas
}

// npmSemLock: "npm ci" exige package-lock.json; pasta sem lock instala com npm install (que gera o lock,
// e aí o npm audit também funciona).
func npmSemLock(base string, notas []string, arquivos map[string]bool) (string, []string) {
	const ci = "      - name: Dependências\n        run: npm ci\n"
	idx := reJobNode.FindAllStringIndex(base, -1)
	var b strings.Builder
	ultimo := 0
	for i, m := range idx {
		fim := len(base)
		if i+1 < len(idx) {
			fim = idx[i+1][0]
		}
		bloco := base[m[0]:fim]
		if !strings.Contains(bloco, ci) {
			continue
		}
		dir := "."
		if w := regexp.MustCompile(`working-directory: (\S+)`).FindStringSubmatch(bloco); w != nil {
			dir = w[1]
		}
		if arquivos[path.Join(dir, "package-lock.json")] || arquivos[path.Join(dir, "npm-shrinkwrap.json")] {
			continue
		}
		b.WriteString(base[ultimo:m[0]])
		b.WriteString(strings.Replace(bloco, ci, "      - name: Dependências (sem package-lock.json)\n        run: npm install --no-audit --no-fund\n", 1))
		ultimo = fim
		notas = append(notas, "Node em "+dir+": sem package-lock.json, as dependências entram com npm install (npm ci exige o lock).")
	}
	b.WriteString(base[ultimo:])
	return b.String(), notas
}
