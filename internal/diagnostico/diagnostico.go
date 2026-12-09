// Package diagnostico lê o que falhou num repositório (jobs da esteira, deploys) e diz a causa em
// português, com a correção: automática (o painel abre um PR ou faz o commit) ou manual (os passos).
package diagnostico

import (
	"regexp"
	"strconv"
	"strings"
)

// Problema é uma causa encontrada. ID é estável e carrega o alvo (ex.: "npm:video/package-lock.json"),
// para o painel refazer o diagnóstico e corrigir sem confiar no que o navegador mandou.
type Problema struct {
	ID     string   `json:"id"`
	Titulo string   `json:"titulo"`
	Causa  string   `json:"causa"`
	Onde   string   `json:"onde"`
	Link   string   `json:"link,omitempty"`
	Trecho []string `json:"trecho,omitempty"`
	Auto   bool     `json:"auto"`
	Acao   string   `json:"acao,omitempty"`
	Passos []string `json:"passos,omitempty"`
	// PedeVercel: a correção existe, mas falta conectar a Vercel (o painel mostra o campo do token).
	PedeVercel bool `json:"pedeVercel,omitempty"`
}

const (
	EsteiraVelha = "esteira-desatualizada"
	DeployVercel = "deploy-vercel"
)

var (
	reHora     = regexp.MustCompile(`^\d{4}-\d\d-\d\dT[\d:.]+Z `)
	reCor      = regexp.MustCompile(`\x1b\[[0-9;]*m`)
	reBaseImg  = regexp.MustCompile(`\((alpine|debian|ubuntu) [^)]*\)\s*│`)
	reTotal    = regexp.MustCompile(`Total: ([1-9]\d*) \(`)
	reLockFS   = regexp.MustCompile(`│\s*(\S*package-lock\.json)\s*│\s*npm\s*│\s*([1-9]\d*)\s*│`)
	reAuditNpm = regexp.MustCompile(`found ([1-9]\d*) vulnerabilit|(\d+) (high|critical) severity vulnerabilit`)
)

// Linhas tira hora e cor de cada linha do log do GitHub Actions.
func Linhas(log string) []string {
	ls := strings.Split(strings.ReplaceAll(log, "\r", ""), "\n")
	for i, l := range ls {
		ls[i] = reCor.ReplaceAllString(reHora.ReplaceAllString(l, ""), "")
	}
	return ls
}

func trecho(ls []string, chaves ...string) []string {
	var out []string
	for _, l := range ls {
		for _, c := range chaves {
			if strings.Contains(l, c) {
				out = append(out, strings.TrimSpace(l))
				break
			}
		}
		if len(out) >= 6 {
			break
		}
	}
	return out
}

// AnalisarJob olha o log de um job que falhou. Devolve ao menos um problema (o genérico, se nenhuma
// regra reconhecer a falha).
func AnalisarJob(job, link, log string) []Problema {
	ls := Linhas(log)
	var ps []Problema

	velha := [][2]string{ // na ordem: a primeira que bater explica o job
		{"Specify a project or solution file", ".NET compilava na raiz do repositório, onde não há solução nem projeto."},
		{"could not read Username for 'https://github.com'", "a promoção buscava as branches sem credencial e quebrava em repositório privado."},
		{"Some specified paths were not resolved, unable to cache", "o cache do Node apontava para um arquivo de dependências que não existe."},
		{"Not a valid object name origin/", "a promoção procurava um ambiente (dev ou hml) que ainda não existia."},
		{"already contains a project with the filename", "a solução montada pela esteira recusou projetos em pastas aninhadas."},
		{"failed to calculate checksum of ref", "o build da imagem usava a pasta do Dockerfile como contexto, e o Dockerfile copia arquivos de outra pasta (o docker-compose usa a raiz)."},
		{"DockerImageNotFoundException", "testes de integração com Testcontainers rodaram no Windows, que não roda contêiner Linux; a versão atual roda esses projetos só no Linux."},
		{"generated/prisma/client.js' or its corresponding type declarations", "o build do Node rodou sem gerar o client do Prisma (ele é gerado no build e não fica no repositório)."},
		{"@prisma/client did not initialize yet", "os testes do Node rodaram sem gerar o client do Prisma."},
		{"The `npm ci` command can only install with an existing package-lock.json", "o job Node usava npm ci numa pasta sem package-lock.json; a versão atual instala com npm install."},
		{"Npgsql.NpgsqlException : Failed to connect to 127.0.0.1", "os testes .NET esperam um PostgreSQL de teste e a esteira não subia nenhum; a versão atual sobe o banco que o teste pede (só no Linux)."},
		{"No such image:", "testes de integração com contêiner rodaram no Windows, que não roda contêiner Linux; a versão atual roda esses projetos só no Linux."},
	}
	for _, r := range velha {
		chave, causa := r[0], r[1]
		if strings.Contains(log, chave) {
			ps = append(ps, Problema{ID: EsteiraVelha, Titulo: "Esteira gerada por uma versão antiga da fábrica",
				Causa: "No job " + job + ", " + causa + " A versão atual da fábrica já corrige isso.",
				Onde:  job, Link: link, Trecho: trecho(ls, chave), Auto: true, Acao: "Atualizar a esteira"})
			break
		}
	}

	// esteira gerada antes do --ignore-unfixed: barra também o que não tem correção publicada
	if strings.Contains(log, "aquasec/trivy") && strings.Contains(log, "--severity HIGH,CRITICAL --exit-code") && !strings.Contains(log, "--ignore-unfixed") && reTotal.MatchString(log) {
		ps = append(ps, Problema{ID: EsteiraVelha, Titulo: "Esteira gerada por uma versão antiga da fábrica",
			Causa: "No job " + job + ", o Trivy barra também vulnerabilidade sem correção publicada, que ninguém consegue resolver. A versão atual da fábrica só barra o que tem versão corrigida (--ignore-unfixed).",
			Onde:  job, Link: link, Auto: true, Acao: "Atualizar a esteira"})
	}

	if dockerfile, ok := strings.CutPrefix(job, "Imagem "); ok && reTotal.MatchString(log) {
		a := AnalisarImagem(log)
		total := a.OS + a.Base + a.App
		if total > 0 {
			var partes []string
			if a.OS > 0 {
				partes = append(partes, strconv.Itoa(a.OS)+" nos pacotes do sistema ("+a.Sistema+"): atualizados na imagem final")
			}
			if a.Base > 0 {
				partes = append(partes, strconv.Itoa(a.Base)+" no npm/yarn que a imagem node traz embutidos: o app não usa em produção, então saem da imagem final")
			}
			if a.App > 0 {
				partes = append(partes, strconv.Itoa(a.App)+" no que o próprio projeto põe na imagem ("+strings.Join(a.AppItens, ", ")+"): isso se corrige nas dependências do projeto")
			}
			p := Problema{ID: "imagem:" + dockerfile, Titulo: "Imagem Docker com " + strconv.Itoa(total) + " vulnerabilidade(s) alta(s) ou crítica(s) corrigíveis",
				Causa: "Em " + dockerfile + ": " + strings.Join(partes, "; ") + ".",
				Onde:  job, Link: link, Trecho: trecho(ls, "│ HIGH", "│ CRITICAL", "Total: ")}
			p.Auto, p.Acao = true, "Corrigir a imagem"
			if a.App > 0 {
				p.Passos = []string{
					"Dependências do app com vulnerabilidade: use a correção do package-lock (card \"Dependências npm\"), se aparecer.",
					"Ferramenta de desenvolvimento dentro da imagem (ex.: typescript, tsx, vitest em node_modules): copie só as dependências de produção para a imagem final (npm ci --omit=dev numa etapa à parte). Se o app roda uma ferramenta em produção (ex.: prisma migrate), mova-a para \"dependencies\".",
				}
			}
			ps = append(ps, p)
		}
	}

	for _, m := range reLockFS.FindAllStringSubmatch(log, -1) {
		ps = append(ps, npm(m[1], m[2], job, link, ls))
	}
	if dir, ok := strings.CutPrefix(job, "Node "); ok && reAuditNpm.MatchString(log) && len(ps) == 0 {
		lock := strings.TrimPrefix(strings.TrimSpace(dir)+"/package-lock.json", "./")
		ps = append(ps, npm(lock, "", job, link, ls))
	}

	if len(ps) == 0 && strings.Contains(job, "Portão") {
		ps = append(ps, Problema{ID: "portao:" + job, Titulo: "O portão de QA barrou",
			Causa: "Algum teste falhou sem ser classificado, ou um critério do qa.ini não foi atendido. É o portão fazendo o trabalho dele.",
			Onde:  job, Link: link, Trecho: trecho(semScript(ls), "##[error]", "✘", "cenários "),
			Passos: []string{"Abra o relatório (artefato qa-relatorio) e veja quais testes falharam.", "Corrija o código ou o teste; se a falha for de ambiente ou instabilidade, classifique com eqa achado.", "Suba de novo no mesmo PR: o portão roda outra vez."}})
	}
	if len(ps) == 0 {
		ps = append(ps, Problema{ID: "falha:" + job, Titulo: "Falha sem correção automática conhecida",
			Causa: "Nenhuma regra do diagnóstico reconheceu a falha do job " + job + ". As linhas abaixo são o erro.",
			Onde:  job, Link: link, Trecho: ultimosErros(ls),
			Passos: []string{"Leia o trecho do erro (ou abra o job).", "Se for falha do código, corrija no PR; se parecer falha da esteira, avise para virar regra nova."}})
	}
	return ps
}

func npm(lock, n, job, link string, ls []string) Problema {
	qt := "vulnerabilidades"
	if n != "" {
		qt = n + " vulnerabilidade(s) alta(s) ou crítica(s)"
	}
	return Problema{ID: "npm:" + lock, Titulo: "Dependências npm com " + qt,
		Causa: lock + " fixa versões de pacotes com falhas de segurança conhecidas que já têm versão corrigida.",
		Onde:  job, Link: link, Trecho: trecho(ls, "│ HIGH", "│ CRITICAL", "Severity: high", "Severity: critical", "vulnerabilit"), Auto: true,
		Acao: "Corrigir as dependências"}
}

func ultimosErros(ls []string) []string {
	var out []string
	for _, l := range ls {
		t := strings.TrimSpace(l)
		lw := strings.ToLower(t)
		if strings.Contains(t, "##[error]") || strings.HasPrefix(lw, "error") || strings.Contains(lw, " error ") || strings.Contains(lw, "fatal:") || strings.Contains(lw, "failed") {
			if !strings.Contains(t, "Process completed with exit code") {
				out = append(out, t)
			}
		}
	}
	if len(out) > 6 {
		out = out[len(out)-6:]
	}
	return out
}

// Juntar remove problemas repetidos (o mesmo ID achado em vários jobs).
func Juntar(ps []Problema) []Problema {
	visto := map[string]int{}
	var out []Problema
	for _, p := range ps {
		if i, ok := visto[p.ID]; ok {
			if !strings.Contains(out[i].Onde, p.Onde) {
				out[i].Onde += ", " + p.Onde
			}
			if c := strings.TrimSuffix(p.Causa, " A versão atual da fábrica já corrige isso."); !strings.Contains(out[i].Causa, strings.TrimPrefix(c, "No job "+p.Onde+", ")) {
				out[i].Causa = strings.TrimSuffix(out[i].Causa, " A versão atual da fábrica já corrige isso.") + " No job " + p.Onde + ", " + strings.TrimPrefix(c, "No job "+p.Onde+", ") + " A versão atual da fábrica já corrige isso."
			}
			for _, t := range p.Trecho {
				if len(out[i].Trecho) < 8 {
					out[i].Trecho = append(out[i].Trecho, t)
				}
			}
			continue
		}
		visto[p.ID] = len(out)
		out = append(out, p)
	}
	return out
}

// CorrigirDockerfile acrescenta a atualização dos pacotes do sistema logo depois do último FROM
// (a imagem final). Devolve false se não souber corrigir ou se a correção já estiver lá.
func CorrigirDockerfile(conteudo, sistema string) (string, bool) {
	var cmd string
	switch sistema {
	case "alpine":
		cmd = "RUN apk upgrade --no-cache"
	case "debian", "ubuntu":
		cmd = "RUN apt-get update && apt-get upgrade -y --no-install-recommends && rm -rf /var/lib/apt/lists/*"
	default:
		return conteudo, false
	}
	if strings.Contains(conteudo, "apk upgrade") || strings.Contains(conteudo, "apt-get upgrade") {
		return conteudo, false
	}
	ls := strings.Split(conteudo, "\n")
	ultimo := -1
	for i, l := range ls {
		if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(l)), "FROM ") {
			ultimo = i
		}
	}
	if ultimo < 0 {
		return conteudo, false
	}
	// pula continuações de linha do FROM (raro, mas válido)
	for ultimo < len(ls)-1 && strings.HasSuffix(strings.TrimSpace(ls[ultimo]), "\\") {
		ultimo++
	}
	novo := append([]string{}, ls[:ultimo+1]...)
	novo = append(novo, "# pacotes do sistema atualizados (correção da Esteira QA: vulnerabilidades com versão corrigida)", cmd)
	novo = append(novo, ls[ultimo+1:]...)
	return strings.Join(novo, "\n"), true
}

// SistemaDaImagem lê no log do Trivy qual sistema a imagem usa (alpine, debian, ubuntu).
func SistemaDaImagem(log string) string {
	if m := reBaseImg.FindStringSubmatch(log); m != nil {
		return m[1]
	}
	return ""
}

// Contar é um atalho para mensagens ("3 de 10").
func Contar(a, b int) string { return strconv.Itoa(a) + " de " + strconv.Itoa(b) }

// semScript tira as linhas que são o próprio script do passo (o GitHub ecoa o script antes de rodar).
func semScript(ls []string) []string {
	var out []string
	for _, l := range ls {
		if !strings.Contains(l, "echo ") {
			out = append(out, l)
		}
	}
	return out
}

// ExplicarPortao: quando os testes fora do Linux falharam por ambiente (contêiner), o portão barrou por
// isso e não por defeito do código. O card do portão passa a dizer.
func ExplicarPortao(ps []Problema) {
	ambiente := false
	for _, p := range ps {
		if p.ID == EsteiraVelha && (strings.Contains(p.Onde, "Testes (") || strings.Contains(p.Causa, "PostgreSQL de teste")) {
			ambiente = true
		}
	}
	if !ambiente {
		return
	}
	for i := range ps {
		if strings.HasPrefix(ps[i].ID, "portao:") {
			ps[i].Causa = "Provavelmente não é defeito do código: as falhas vêm do ambiente de teste (contêiner no Windows ou banco de teste que a esteira não subia; veja o card da esteira). Atualize a esteira e o portão roda de novo; se ainda barrar, aí são falhas reais."
			ps[i].Passos = []string{"Clique em Atualizar a esteira (card acima).", "Espere a esteira rodar no PR e diagnostique de novo."}
		}
	}
}
