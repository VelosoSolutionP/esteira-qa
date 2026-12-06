package diagnostico

import (
	"regexp"
	"strconv"
	"strings"
)

// AnaliseImagem separa o que o Trivy achou numa imagem pela origem, porque cada origem tem um conserto:
//   - OS: pacotes do sistema (alpine, debian, ubuntu) → atualizar os pacotes na imagem final;
//   - Base: ferramentas que a imagem base traz e o app não usa (npm, corepack, yarn da imagem node) → tirar da imagem final;
//   - App: o que o próprio projeto pôs na imagem (node_modules, binários) → lockfile/dependências do projeto.
type AnaliseImagem struct {
	Sistema  string
	OS       int
	Base     int
	App      int
	AppItens []string
}

// linha da tabela-resumo do Trivy: │ alvo │ tipo │ vulnerabilidades │ ...
var reResumoTrivy = regexp.MustCompile(`^│\s*([^│]+?)\s*│\s*(alpine|debian|ubuntu|redhat|node-pkg|gobinary|jar|python-pkg|gemspec|rustbinary|dotnet-core|nuget)\s*│\s*(\d+|-)\s*│`)

// AnalisarImagem lê a tabela-resumo do Trivy no log de um job de imagem.
func AnalisarImagem(log string) AnaliseImagem {
	a := AnaliseImagem{Sistema: SistemaDaImagem(log)}
	visto := map[string]bool{}
	for _, l := range Linhas(log) {
		m := reResumoTrivy.FindStringSubmatch(strings.TrimSpace(l))
		if m == nil || m[3] == "-" || m[3] == "0" {
			continue
		}
		alvo, tipo := m[1], m[2]
		if visto[alvo+tipo] {
			continue
		}
		visto[alvo+tipo] = true
		n, _ := strconv.Atoi(m[3])
		switch {
		case tipo == "alpine" || tipo == "debian" || tipo == "ubuntu" || tipo == "redhat":
			a.OS += n
		case daBase(alvo):
			a.Base += n
		default:
			a.App += n
			a.AppItens = append(a.AppItens, alvo+" ("+tipo+")")
		}
	}
	return a
}

// daBase: caminhos que vêm da imagem node oficial, não do projeto.
func daBase(alvo string) bool {
	for _, p := range []string{"usr/local/lib/node_modules/npm/", "usr/local/lib/node_modules/corepack/", "opt/yarn-", "usr/local/lib/node_modules/npm", "usr/local/lib/node_modules/corepack"} {
		if strings.HasPrefix(alvo, p) {
			return true
		}
	}
	return false
}

var (
	reUsaNpm = regexp.MustCompile(`\b(npm|yarn|corepack|pnpm)\b`)
	reNpx    = regexp.MustCompile(`\bnpx\s+(?:--?[a-z-]+\s+)*([@a-z0-9][a-z0-9._/@-]*)`)
)

// CorrigirImagem corrige a imagem final do Dockerfile conforme a análise. Devolve o Dockerfile novo,
// o que foi feito (para o PR) e se mudou algo.
func CorrigirImagem(conteudo string, a AnaliseImagem) (string, []string, bool) {
	ls := strings.Split(conteudo, "\n")
	ultimo := -1
	for i, l := range ls {
		if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(l)), "FROM ") {
			ultimo = i
		}
	}
	if ultimo < 0 {
		return conteudo, nil, false
	}
	fimFrom := ultimo
	for fimFrom < len(ls)-1 && strings.HasSuffix(strings.TrimSpace(ls[fimFrom]), "\\") {
		fimFrom++
	}
	final := ls[fimFrom+1:]
	var inserir, feito []string

	if a.OS > 0 && !strings.Contains(conteudo, "apk upgrade") && !strings.Contains(conteudo, "apt-get upgrade") {
		switch a.Sistema {
		case "alpine":
			inserir = append(inserir, "RUN apk upgrade --no-cache")
		case "debian", "ubuntu":
			inserir = append(inserir, "RUN apt-get update && apt-get upgrade -y --no-install-recommends && rm -rf /var/lib/apt/lists/*")
		}
		if len(inserir) > 0 {
			feito = append(feito, "atualiza os pacotes do sistema ("+a.Sistema+") na imagem final")
		}
	}

	// dependências de desenvolvimento copiadas para a imagem final: poda com npm prune (precisa do
	// package.json/lock na imagem final; o npm sai depois, na remoção abaixo)
	if a.App > 0 && !strings.Contains(conteudo, "npm prune") {
		iMod, temPkg := -1, false
		for i, l := range final {
			u := strings.ToUpper(strings.TrimSpace(l))
			if strings.HasPrefix(u, "COPY") && strings.Contains(l, "node_modules") {
				iMod = i
			}
			if strings.HasPrefix(u, "COPY") && strings.Contains(l, "package") && strings.Contains(l, ".json") {
				temPkg = true
			}
		}
		userAntes := false
		for i := 0; i <= iMod && iMod >= 0; i++ {
			u := strings.Fields(strings.TrimSpace(final[i]))
			if len(u) > 1 && strings.EqualFold(u[0], "USER") && u[1] != "root" && u[1] != "0" {
				userAntes = true
			}
		}
		if iMod >= 0 && temPkg && !userAntes {
			final = append(final[:iMod+1], append([]string{"RUN npm prune --omit=dev --no-audit --no-fund"}, final[iMod+1:]...)...)
			feito = append(feito, "a imagem final fica só com as dependências de produção (npm prune --omit=dev): ferramentas de desenvolvimento como typescript, tsx e vitest não vão para produção")
		}
	}

	depois := -1 // posição (em final) depois da qual entra a remoção do npm; -1 = logo após o FROM
	var tiraNpm string
	if a.Base > 0 && !strings.Contains(conteudo, "/usr/local/lib/node_modules/npm") {
		// node_modules presente na imagem final: npx <ferramenta> do comando de subida vira o binário local
		temModulos := false
		for _, l := range final {
			u := strings.ToUpper(strings.TrimSpace(l))
			if (strings.HasPrefix(u, "COPY") && strings.Contains(l, "node_modules")) || (strings.HasPrefix(u, "RUN") && reUsaNpm.MatchString(l)) {
				temModulos = true
			}
		}
		novoFinal := append([]string{}, final...)
		trocou, usaNaSubida, ultimoUso, userAntes := false, false, -1, false
		for i, l := range novoFinal {
			t := strings.TrimSpace(l)
			u := strings.ToUpper(t)
			if strings.HasPrefix(t, "#") {
				continue
			}
			subida := strings.HasPrefix(u, "CMD") || strings.HasPrefix(u, "ENTRYPOINT")
			if subida && temModulos && reNpx.MatchString(l) {
				novoFinal[i] = reNpx.ReplaceAllStringFunc(l, func(m string) string {
					trocou = true
					return "./node_modules/.bin/" + reNpx.FindStringSubmatch(m)[1]
				})
				l = novoFinal[i]
			}
			usa := reUsaNpm.MatchString(l) || strings.Contains(l, "npx ")
			switch {
			case usa && subida:
				usaNaSubida = true
			case usa:
				ultimoUso = i
			}
		}
		// a remoção precisa de root: se um USER troca de usuário antes dela, não dá para inserir ali
		for i := 0; i <= ultimoUso && i < len(novoFinal); i++ {
			u := strings.Fields(strings.TrimSpace(novoFinal[i]))
			if len(u) > 1 && strings.EqualFold(u[0], "USER") && u[1] != "root" && u[1] != "0" {
				userAntes = true
			}
		}
		if !usaNaSubida && !userAntes {
			final, depois = novoFinal, ultimoUso
			tiraNpm = "RUN rm -rf /usr/local/lib/node_modules/npm /usr/local/lib/node_modules/corepack /opt/yarn-* \\\n    /usr/local/bin/npm /usr/local/bin/npx /usr/local/bin/corepack /usr/local/bin/yarn /usr/local/bin/yarnpkg"
			f := "tira da imagem final o npm, o corepack e o yarn que vêm na imagem node, depois do último uso no build (o app não usa em produção)"
			if trocou {
				f += "; `npx <ferramenta>` no comando de subida vira `./node_modules/.bin/<ferramenta>` (a mesma ferramenta, já instalada no projeto)"
			}
			feito = append(feito, f)
		}
	}

	if len(inserir) == 0 && tiraNpm == "" {
		return conteudo, nil, false
	}
	novo := append([]string{}, ls[:fimFrom+1]...)
	if len(inserir) > 0 {
		novo = append(novo, "# correção da Esteira QA: pacotes do sistema com versão corrigida")
		novo = append(novo, inserir...)
	}
	for i := -1; i < len(final); i++ {
		if i >= 0 {
			novo = append(novo, final[i])
		}
		if i == depois && tiraNpm != "" {
			// continuações de linha do RUN que usou o npm
			for i >= 0 && i+1 < len(final) && strings.HasSuffix(strings.TrimSpace(final[i]), "\\") {
				i++
				novo = append(novo, final[i])
			}
			novo = append(novo, "# correção da Esteira QA: o npm da imagem base não vai para produção", tiraNpm)
		}
	}
	return strings.Join(novo, "\n"), feito, true
}

var reBinLocal = regexp.MustCompile(`(?:\./)?node_modules/\.bin/([a-z0-9][a-z0-9._-]*)`)

// FerramentasDaSubida: binários do projeto que o comando de subida (CMD/ENTRYPOINT) da imagem final usa.
func FerramentasDaSubida(conteudo string) []string {
	ls := strings.Split(conteudo, "\n")
	ultimo := 0
	for i, l := range ls {
		if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(l)), "FROM ") {
			ultimo = i
		}
	}
	visto := map[string]bool{}
	var out []string
	for _, l := range ls[ultimo:] {
		u := strings.ToUpper(strings.TrimSpace(l))
		if !strings.HasPrefix(u, "CMD") && !strings.HasPrefix(u, "ENTRYPOINT") {
			continue
		}
		for _, m := range append(reBinLocal.FindAllStringSubmatch(l, -1), reNpx.FindAllStringSubmatch(l, -1)...) {
			if !visto[m[1]] {
				visto[m[1]] = true
				out = append(out, m[1])
			}
		}
	}
	return out
}
