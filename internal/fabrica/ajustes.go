package fabrica

import (
	"path"
	"regexp"
	"strings"
)

// ajustarZest corrige, com os arquivos reais do repositório, dois casos em que a saída do gerador
// do ZEST quebra: job .NET rodando na raiz sem solução nem projeto lá, e cache do setup-node
// apontando para um lockfile que não existe. Devolve o YAML e uma nota por ajuste feito.
func ajustarZest(base string, arquivos map[string]bool) (string, []string) {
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
          git ls-files '*.csproj' '*.fsproj' '*.vbproj' | grep -vE '(^|/)(exemplos|examples|fixtures|testdata)/' | xargs -r dotnet sln esteira.sln* add
`+restore, 1)
		notas = append(notas, ".NET: o repositório não tem solução na raiz; a esteira monta uma (esteira.sln) com todos os projetos antes de compilar.")
	}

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
	return base, notas
}
