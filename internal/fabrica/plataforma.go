package fabrica

import (
	"path"
	"sort"
	"strings"
)

// Plataformas atendidas pela fábrica. A régua é a mesma em todas: testes por stack e sistema,
// segurança do repositório, imagens com Trivy, promoção (pe), portão de QA (eqa) e esteira-ok.
const (
	GitHub = "github"
	GitLab = "gitlab"
	Azure  = "azure"
)

// passoCI: um passo de receita independente de plataforma (as receitas nascem no formato do
// GitHub Actions; aqui elas viram comando + pasta para o GitLab e o Azure).
type passoCI struct {
	Nome    string
	Dir     string
	SoLinux bool
	Corpo   string
}

// passosDe lê os passos que passo() escreveu.
func passosDe(r Receita) []passoCI {
	var out []passoCI
	for _, bloco := range strings.Split(r.passos, "      - name: ")[1:] {
		linhas := strings.Split(bloco, "\n")
		p := passoCI{Nome: strings.TrimSpace(linhas[0]), Dir: "."}
		var corpo []string
		noRun := false
		for _, l := range linhas[1:] {
			switch {
			case noRun && strings.HasPrefix(l, "          "):
				corpo = append(corpo, strings.TrimPrefix(l, "          "))
			case strings.HasPrefix(l, "        if: runner.os == 'Linux'"):
				p.SoLinux = true
			case strings.HasPrefix(l, "        working-directory: "):
				p.Dir = strings.TrimPrefix(l, "        working-directory: ")
			case strings.HasPrefix(l, "        run: |"):
				noRun = true
			}
		}
		p.Corpo = strings.Join(corpo, "\n")
		out = append(out, p)
	}
	return out
}

// imagemDoSetup: imagem de contêiner com a ferramenta de cada stack (GitLab e Azure em contêiner).
func imagemDoSetup(setup string) string {
	parte := strings.SplitN(setup, ":", 3)
	switch parte[0] {
	case "go":
		return "golang:1"
	case "dotnet":
		return "mcr.microsoft.com/dotnet/sdk:10.0"
	case "node":
		return "node:22"
	case "python":
		return "python:3.12"
	case "java":
		v := "21"
		if len(parte) > 1 && parte[1] != "" {
			v = parte[1]
		}
		return "eclipse-temurin:" + v
	case "php":
		return "composer:2"
	case "ruby":
		return "ruby:3.3"
	case "rust":
		return "rust:1"
	case "dart":
		return "dart:stable"
	case "flutter":
		return "ghcr.io/cirruslabs/flutter:stable"
	}
	return "ubuntu:24.04"
}

// imagemDocker: um Dockerfile do repositório e o contexto certo do build.
type imagemDocker struct {
	Dockerfile string
	Contexto   string
}

func imagensDo(ra repoArqs) []imagemDocker {
	compose := contextosDoCompose(ra.tem, ra.ler)
	var out []imagemDocker
	for _, p := range ra.lista {
		b := path.Base(p)
		if ignorar.MatchString(p) || !(b == "Dockerfile" || strings.HasSuffix(b, ".Dockerfile") || strings.HasPrefix(b, "Dockerfile.")) {
			continue
		}
		ctx := path.Dir(p)
		if c, ok := compose[p]; ok {
			ctx = c
		} else if f := fontesCopy(ra.ler(p)); len(f) > 0 && !todasEm(ctx, f, ra.tem) && todasEm(".", f, ra.tem) {
			ctx = "."
		}
		out = append(out, imagemDocker{Dockerfile: p, Contexto: ctx})
		if len(out) == 6 {
			break
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Dockerfile < out[j].Dockerfile })
	return out
}

// importacoes: linhas de shell que importam no eqa os resultados de cada receita, por sistema.
// $d é a pasta de resultados do sistema $so.
func importacoes(rs []Receita) string {
	var b strings.Builder
	for _, r := range rs {
		linha := ""
		if strings.Contains(r.glob, "**") || strings.Contains(r.glob, "/") {
			pasta := strings.SplitN(r.glob, "/", 2)[0]
			linha = "imp " + r.Formato + ` "$so" $(find "$d/` + pasta + `" -name '*` + path.Ext(r.glob) + `' 2>/dev/null)`
		} else {
			linha = "imp " + r.Formato + ` "$so" "$d/` + r.glob + `"`
		}
		if r.SoLinux {
			linha = `if [ "$so" = linux ]; then ` + linha + "; fi"
		}
		b.WriteString(linha + "\n")
	}
	return b.String()
}

func indentar(s, pre string) string {
	var b strings.Builder
	for _, l := range strings.Split(strings.TrimRight(s, "\n"), "\n") {
		if l == "" {
			b.WriteString("\n")
			continue
		}
		b.WriteString(pre + l + "\n")
	}
	return b.String()
}
