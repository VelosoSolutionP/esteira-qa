package painel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/VelosoSolutionP/esteira-qa/internal/diagnostico"
	"github.com/VelosoSolutionP/esteira-qa/internal/github"
)

type resumoDeploy struct {
	Vistos     int    `json:"vistos"`
	Falhos     int    `json:"falhos"`
	Estado     string `json:"estado"`
	Descricao  string `json:"descricao"`
	URL        string `json:"url"`
	Ambiente   string `json:"ambiente"`
	Ultimo     string `json:"ultimo"`
	SemSucesso bool   `json:"semSucesso"`
}

type resultadoDiag struct {
	Repo       string                 `json:"repo"`
	Verificado time.Time              `json:"verificado"`
	Execucoes  []github.Execucao      `json:"execucoes"`
	Deploy     *resumoDeploy          `json:"deploy,omitempty"`
	Problemas  []diagnostico.Problema `json:"problemas"`
	Rodando    int                    `json:"rodando"`

	logs      map[string]string // job → log, para a correção que precisa ler o log de novo
	ref       string            // ref do último deploy
	urlDeploy string            // endereço do último deploy (dá o projeto e o time da Vercel)
}

func (f *Fabrica) diagnostico(w http.ResponseWriter, r *http.Request) {
	repo := r.URL.Query().Get("repo")
	if !nomeRepo.MatchString(repo) {
		http.Error(w, "repo inválido (use dono/nome)", http.StatusBadRequest)
		return
	}
	d, err := f.diagnosticar(repo)
	if err != nil {
		falhar(w, err)
		return
	}
	responder(w, d)
}

func (f *Fabrica) diagnosticar(repo string) (*resultadoDiag, error) {
	return f.diagnosticarCom(repo, false)
}

// diagnosticarCom: soConcluidas ignora a execução que ainda roda (a correção precisa do último
// resultado conhecido; senão a primeira correção de um lote dispara uma execução e esconde as demais).
func (f *Fabrica) diagnosticarCom(repo string, soConcluidas bool) (*resultadoDiag, error) {
	d := &resultadoDiag{Repo: repo, Verificado: time.Now(), Execucoes: []github.Execucao{}, Problemas: []diagnostico.Problema{}, logs: map[string]string{}}
	var ps []diagnostico.Problema

	// esteira: a execução concluída mais recente de cada workflow
	execs, err := f.GH.Execucoes(repo, 40)
	if err != nil {
		return nil, err
	}
	// PR da esteira aberto e ainda não mesclado: o ci.yml da branch padrão é o antigo
	prEsteira, verde := f.prEsteiraAberto(repo)
	pendente := prEsteira != nil
	visto := map[string]bool{}
	for _, x := range execs {
		// por arquivo de workflow (o nome pode mudar quando a esteira substitui o CI antigo);
		// a branch da esteira conta à parte só enquanto o PR dela está aberto
		chave := x.Caminho
		if chave == "" {
			chave = x.Nome
		}
		if x.Branch == branchEsteira {
			if !pendente {
				continue
			}
			chave += "#esteira"
		}
		if soConcluidas && x.Status != "completed" {
			continue
		}
		if visto[chave] || len(visto) >= 4 {
			continue
		}
		visto[chave] = true
		// a mais recente ainda roda (ex.: depois de uma correção): o resultado antigo já não vale
		if x.Status != "completed" {
			d.Execucoes = append(d.Execucoes, x)
			d.Rodando++
			continue
		}
		d.Execucoes = append(d.Execucoes, x)
		if x.Conclusao != "failure" {
			continue
		}
		if pendente && x.Branch != branchEsteira && x.Caminho == ".github/workflows/ci.yml" {
			p := diagnostico.Problema{ID: CIAntigo, Titulo: "O CI antigo do repositório está vermelho",
				Causa: "A falha em " + x.Branch + " é do workflow que já existia (" + x.Nome + "). O PR da esteira substitui esse arquivo: depois do merge dele, este CI deixa de existir.",
				Onde:  x.Nome + " · " + x.Branch, Link: x.URL}
			if verde {
				p.Auto = true
				p.Acao = fmt.Sprintf("Fazer merge do PR da esteira (#%d, verde)", prEsteira.Numero)
				p.Causa += fmt.Sprintf(" A esteira do PR #%d já passou inteira (esteira-ok verde): o merge resolve.", prEsteira.Numero)
			} else {
				p.Passos = []string{"Espere a esteira do PR #" + fmt.Sprint(prEsteira.Numero) + " terminar verde (ou corrija o que ela apontar acima).", "Volte aqui: o botão de merge aparece neste card."}
			}
			ps = append(ps, p)
			continue
		}
		jobs, err := f.GH.Jobs(repo, x.ID)
		if err != nil {
			return nil, err
		}
		outros := 0
		for _, j := range jobs {
			if j.Resultado == "failure" && j.Nome != "esteira-ok" {
				outros++
			}
		}
		lidos := 0
		for _, j := range jobs {
			// os testes rodam com "|| true" (o portão decide): um job de testes verde fora do Linux
			// ainda pode esconder falha de ambiente, então ele também é lido
			if j.Resultado == "success" && strings.HasPrefix(j.Nome, "Testes (") && j.Nome != "Testes (linux)" && lidos < 10 {
				lidos++
				log, _ := f.GH.LogJob(repo, j.ID)
				for _, p := range diagnostico.AnalisarJob(j.Nome, j.URL, log) {
					if p.ID == diagnostico.EsteiraVelha {
						ps = append(ps, p)
					}
				}
				continue
			}
			if j.Resultado != "failure" || lidos >= 10 || (j.Nome == "esteira-ok" && outros > 0) {
				continue
			}
			lidos++
			log, err := f.GH.LogJob(repo, j.ID)
			if err != nil {
				log = ""
			}
			d.logs[j.Nome] = log
			ps = append(ps, diagnostico.AnalisarJob(j.Nome, j.URL, log)...)
		}
	}

	// deploys (Vercel, Netlify e afins publicam o resultado no GitHub)
	if p := f.diagDeploy(repo, d); p != nil {
		ps = append([]diagnostico.Problema{*p}, ps...)
	}
	d.Problemas = diagnostico.Juntar(ps)
	// imagem que quebrou no build com dependência npm vulnerável no mesmo repositório: é efeito das dependências
	temNpm := false
	for _, p := range d.Problemas {
		if strings.HasPrefix(p.ID, "npm:") && p.Auto {
			temNpm = true
		}
	}
	for i, p := range d.Problemas {
		if temNpm && strings.HasPrefix(p.ID, "falha:Imagem ") {
			d.Problemas[i].Titulo = "A imagem não compila com as dependências atuais"
			d.Problemas[i].Causa = "O build da imagem quebrou instalando ou usando as dependências npm (linhas abaixo). Corrija primeiro as dependências (card acima): a imagem é reconstruída na mesma esteira."
		}
	}
	// ordem do "Corrigir": primeiro a esteira nova (ela reescreve o ci.yml), por último o merge
	peso := func(id string) int {
		switch id {
		case diagnostico.EsteiraVelha:
			return 0
		case CIAntigo:
			return 2
		}
		return 1
	}
	sort.SliceStable(d.Problemas, func(i, j int) bool { return peso(d.Problemas[i].ID) < peso(d.Problemas[j].ID) })
	diagnostico.ExplicarPortao(d.Problemas)
	if d.Problemas == nil {
		d.Problemas = []diagnostico.Problema{}
	}
	return d, nil
}

func (f *Fabrica) diagDeploy(repo string, d *resultadoDiag) *diagnostico.Problema {
	deps, err := f.GH.Deploys(repo, 10)
	if err != nil || len(deps) == 0 {
		return nil
	}
	res := &resumoDeploy{Vistos: len(deps), SemSucesso: true}
	for i, dep := range deps {
		st, err := f.GH.UltimoStatus(repo, dep.ID)
		if err != nil {
			continue
		}
		if st.Estado == "failure" || st.Estado == "error" {
			res.Falhos++
		}
		if st.Estado == "success" {
			res.SemSucesso = false
		}
		if i == 0 {
			res.Estado, res.Descricao, res.URL, res.Ambiente, res.Ultimo = st.Estado, st.Descricao, st.URL, dep.Ambiente, dep.Sha
			d.ref, d.urlDeploy = dep.Ref, st.URL
		}
	}
	d.Deploy = res
	if res.Estado != "failure" && res.Estado != "error" {
		return nil
	}
	onde := "deploy em " + res.Ambiente
	falhos := diagnostico.Contar(res.Falhos, res.Vistos) + " deploys recentes falharam"
	if strings.Contains(strings.ToLower(res.Descricao), "blocked") {
		p := &diagnostico.Problema{ID: diagnostico.DeployVercel, Titulo: "Deploy bloqueado pela Vercel", Onde: onde, Link: res.URL}
		c, err := f.GH.Commit(repo, res.Ultimo)
		autor := ""
		if err == nil && c.Autor != nil {
			autor = c.Autor.Login
		}
		dominio := ""
		if err == nil {
			if i := strings.LastIndex(c.Commit.Autor.Email, "@"); i >= 0 {
				dominio = c.Commit.Autor.Email[i:]
			}
		}
		if autor == "" {
			p.Causa = "A Vercel só publica commits de quem ela reconhece como dono do projeto. O último commit usa o e-mail …" + dominio +
				", que não está ligado a nenhuma conta do GitHub, então ela bloqueia. " + falhos + "."
			p.Passos = []string{"Em github.com/settings/emails, adicione e confirme o e-mail …" + dominio + ": os commits passam a ser da sua conta.",
				"Ou, neste repositório: git config user.email <o e-mail da sua conta do GitHub>."}
		} else {
			p.Causa = "O último commit é da conta " + autor + " do GitHub e mesmo assim foi bloqueado: a Vercel não reconhece essa conta como dona do projeto. " +
				"Acontece quando a conta da Vercel está ligada a outro login do GitHub, ou com repositório privado no plano Hobby (que não aceita colaborador). " + falhos + "."
			p.Passos = []string{"Na Vercel: Account Settings → Authentication, conecte a conta " + autor + " do GitHub (a mesma que faz os commits).",
				"Ou deixe o repositório público, ou passe o projeto para o plano Pro."}
		}
		if err == nil {
			p.Trecho = []string{"Deployment was blocked · commit " + res.Ultimo[:7] + " · autor: " + c.Commit.Autor.Nome + " <…" + dominio + "> · conta: " + map[bool]string{true: autor, false: "nenhuma"}[autor != ""]}
		}
		if f.tokenVercel() != "" {
			p.Auto, p.Acao = true, "Publicar agora pela sua conta da Vercel"
			p.Passos = append([]string{"O botão publica este commit pela conta dona do projeto (sem o bloqueio). Os passos abaixo evitam que os próximos voltem a ser bloqueados."}, p.Passos...)
		} else {
			p.PedeVercel = true
		}
		return p
	}
	return &diagnostico.Problema{ID: "deploy-falhou", Titulo: "O deploy falhou",
		Causa: "Último deploy: " + res.Descricao + ". " + falhos + ".", Onde: onde, Link: res.URL,
		Passos: []string{"Abra o deploy pelo link e veja o log do build na plataforma.", "Corrija e suba de novo."}}
}

type pedidoCorrecao struct {
	Repo string `json:"repo"`
	ID   string `json:"id"`
}

var slugAlvo = regexp.MustCompile(`[^a-z0-9]+`)

func (f *Fabrica) corrigir(w http.ResponseWriter, r *http.Request) {
	var p pedidoCorrecao
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p); err != nil || !nomeRepo.MatchString(p.Repo) || p.ID == "" {
		http.Error(w, "pedido inválido", http.StatusBadRequest)
		return
	}
	// refaz o diagnóstico: só corrige o que ainda está quebrado, com o alvo que o servidor achou
	d, err := f.diagnosticarCom(p.Repo, true)
	if err != nil {
		falhar(w, err)
		return
	}
	var alvo *diagnostico.Problema
	for i := range d.Problemas {
		if d.Problemas[i].ID == p.ID {
			alvo = &d.Problemas[i]
		}
	}
	if alvo == nil {
		falhar(w, errors.New("esse problema não aparece mais no diagnóstico: atualize a página"))
		return
	}
	if !alvo.Auto {
		falhar(w, errors.New("esse problema não tem correção automática: siga os passos"))
		return
	}
	out, err := f.aplicar(r, d, alvo)
	if err != nil {
		falhar(w, err)
		return
	}
	responder(w, out)
}

type itemLote struct {
	ID       string     `json:"id"`
	Titulo   string     `json:"titulo"`
	Ok       bool       `json:"ok"`
	Mensagem string     `json:"mensagem"`
	PR       *github.PR `json:"pr,omitempty"`
}

// corrigirTudo aplica, a partir de um diagnóstico só, todas as correções automáticas, na ordem certa.
func (f *Fabrica) corrigirTudo(w http.ResponseWriter, r *http.Request) {
	var p pedidoCorrecao
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p); err != nil || !nomeRepo.MatchString(p.Repo) {
		http.Error(w, "pedido inválido", http.StatusBadRequest)
		return
	}
	d, err := f.diagnosticarCom(p.Repo, true)
	if err != nil {
		falhar(w, err)
		return
	}
	out := []itemLote{}
	for i := range d.Problemas {
		pb := &d.Problemas[i]
		if !pb.Auto {
			continue
		}
		res, err := f.aplicar(r, d, pb)
		it := itemLote{ID: pb.ID, Titulo: pb.Titulo, Ok: err == nil, Mensagem: res.Mensagem, PR: res.PR}
		if err != nil {
			it.Mensagem = err.Error()
		}
		out = append(out, it)
	}
	responder(w, map[string]any{"itens": out})
}

type resultadoCorrecao struct {
	Mensagem string     `json:"mensagem"`
	PR       *github.PR `json:"pr,omitempty"`
	Commit   string     `json:"commit,omitempty"`
}

func (f *Fabrica) aplicar(r *http.Request, d *resultadoDiag, p *diagnostico.Problema) (resultadoCorrecao, error) {
	repo := d.Repo
	switch {
	case p.ID == diagnostico.EsteiraVelha:
		pr, _, err := f.abrirEsteira(r, pedidoEsteira{Repo: repo, Sistemas: []string{"linux", "windows"}})
		if err != nil {
			return resultadoCorrecao{}, err
		}
		return resultadoCorrecao{Mensagem: "PR da esteira atualizado com a versão atual da fábrica.", PR: &pr}, nil

	case p.ID == CIAntigo:
		pr, verde := f.prEsteiraAberto(repo)
		if pr == nil {
			return resultadoCorrecao{Mensagem: "O PR da esteira já não está aberto: nada a fazer."}, nil
		}
		if !verde {
			return resultadoCorrecao{}, fmt.Errorf("a esteira do PR #%d ainda não está verde: espere terminar", pr.Numero)
		}
		if err := f.GH.Merge(repo, pr.Numero, pr.Head.Sha, fmt.Sprintf("Esteira com portão de QA (#%d)", pr.Numero)); err != nil {
			return resultadoCorrecao{}, fmt.Errorf("o GitHub recusou o merge do PR #%d: %w", pr.Numero, err)
		}
		pr.Merged, pr.Estado = true, "closed"
		return resultadoCorrecao{Mensagem: fmt.Sprintf("PR #%d mesclado: a esteira nova está na branch padrão e o CI antigo saiu.", pr.Numero), PR: pr}, nil

	case p.ID == diagnostico.DeployVercel:
		if f.tokenVercel() == "" {
			return resultadoCorrecao{}, errors.New("conecte a Vercel primeiro (campo no card)")
		}
		url, err := f.publicarVercel(r.Context(), repo, d)
		if err != nil {
			return resultadoCorrecao{}, err
		}
		return resultadoCorrecao{Mensagem: "Deploy criado pela sua conta da Vercel: " + url}, nil

	case strings.HasPrefix(p.ID, "imagem:"):
		df := strings.TrimPrefix(p.ID, "imagem:")
		var analise diagnostico.AnaliseImagem
		for _, job := range strings.Split(p.Onde, ", ") {
			if x := diagnostico.AnalisarImagem(d.logs[job]); x.OS+x.Base+x.App > 0 {
				analise = x
			}
		}
		return f.prDeArquivos(repo, "imagem-"+df, "fix(imagem): corrige as vulnerabilidades da imagem final de "+df,
			"O Trivy achou vulnerabilidades com versão corrigida na imagem final de `"+df+"`. A esteira deste PR reconstrói e reexamina a imagem antes de qualquer merge.",
			func(destino string) ([]github.ArquivoNovo, string, error) {
				b, err := f.GH.Arquivo(repo, df, destino)
				if err != nil || b == nil {
					return nil, "", fmt.Errorf("não achei %s em %s", df, destino)
				}
				novo, feito, ok := diagnostico.CorrigirImagem(string(b), analise)
				if !ok {
					return nil, "", fmt.Errorf("não sei corrigir %s automaticamente: a imagem final usa npm/yarn em produção, ou a correção já está aplicada", df)
				}
				arqs := []github.ArquivoNovo{{Caminho: df, Conteudo: novo}}
				if strings.Contains(novo, "npm prune --omit=dev") {
					// ferramenta que a subida usa (ex.: prisma migrate) não pode sumir na poda: vira dependência de produção.
					// O package.json vem do estado mais novo (o PR da esteira pode ter a correção de dependências).
					ref := destino
					if pr, _ := f.prEsteiraAberto(repo); pr != nil {
						ref = branchEsteira
					}
					mais, msg, err := f.moverParaProducao(r.Context(), repo, path.Dir(df), ref, diagnostico.FerramentasDaSubida(novo))
					if err != nil {
						return nil, "", err
					}
					arqs = append(arqs, mais...)
					if msg != "" {
						feito = append(feito, msg)
					}
				}
				return arqs, "O que muda:\n- " + strings.Join(feito, "\n- "), nil
			})

	case strings.HasPrefix(p.ID, "npm:"):
		lock := strings.TrimPrefix(p.ID, "npm:")
		return f.prDeArquivos(repo, "npm-"+lock, "fix(deps): npm audit fix em "+path.Dir(lock),
			"Vulnerabilidades conhecidas com versão corrigida em `"+lock+"`, corrigidas com `npm audit fix` (sem rodar nenhum script do projeto). A esteira deste PR roda os testes antes de qualquer merge.",
			func(destino string) ([]github.ArquivoNovo, string, error) {
				return f.npmAuditFix(r.Context(), repo, lock, destino)
			})
	}
	return resultadoCorrecao{}, errors.New("correção desconhecida")
}

// prDeArquivos grava os arquivos numa branch de correção a partir do ambiente mais baixo e abre o PR.
func (f *Fabrica) prDeArquivos(repo, alvo, titulo, corpo string, gerar func(destino string) ([]github.ArquivoNovo, string, error)) (resultadoCorrecao, error) {
	info, err := f.GH.Repo(repo)
	if err != nil {
		return resultadoCorrecao{}, err
	}
	destino := f.destinoPR(repo, info)
	// com o PR da esteira aberto, a correção entra nele: é lá que a esteira roda e o merge leva tudo junto
	if prE, _ := f.prEsteiraAberto(repo); prE != nil {
		// parte sempre do arquivo original do projeto (o PR da esteira só tem a esteira e as correções):
		// refazer a correção substitui uma tentativa anterior em vez de empilhar sobre ela
		arqs, nota, err := gerar(destino)
		if err != nil {
			return resultadoCorrecao{}, err
		}
		msg := titulo + "\n\n" + corpo
		if nota != "" {
			msg += "\n\n" + nota
		}
		if _, err := f.GH.CommitarEmBranch(repo, branchEsteira, branchEsteira, msg+"\n\nCorreção automática do diagnóstico da Esteira QA.", arqs); err != nil {
			return resultadoCorrecao{}, err
		}
		return resultadoCorrecao{Mensagem: fmt.Sprintf("Correção adicionada ao PR #%d da esteira; ela roda de novo lá.", prE.Numero), PR: prE}, nil
	}
	arqs, nota, err := gerar(destino)
	if err != nil {
		return resultadoCorrecao{}, err
	}
	if nota != "" {
		corpo += "\n\n" + nota
	}
	branch := "esteira-qa/corrigir-" + strings.Trim(slugAlvo.ReplaceAllString(strings.ToLower(alvo), "-"), "-")
	if _, err := f.GH.CommitarEmBranch(repo, destino, branch, titulo+"\n\nCorreção automática do diagnóstico da Esteira QA.", arqs); err != nil {
		return resultadoCorrecao{}, err
	}
	pr, err := f.GH.AbrirPR(repo, branch, destino, titulo, corpo+"\n\nAberto pelo menu **Corrigir** da Esteira QA. A esteira roda neste PR; o merge só libera com `esteira-ok` verde.\n\n🤖 Generated with [Claude Code](https://claude.com/claude-code)")
	if err != nil {
		return resultadoCorrecao{}, err
	}
	return resultadoCorrecao{Mensagem: "PR aberto para " + destino + ".", PR: &pr}, nil
}

// npmAuditFix roda o npm numa pasta temporária só com package.json e o lockfile: nenhum script do
// projeto executa (--ignore-scripts) e nada é instalado (--package-lock-only). Primeiro a correção
// segura; se ela não mudar nada, sobe a versão maior das dependências diretas que o npm aponta como
// conserto (o PR diz quais, e a esteira testa).
func (f *Fabrica) npmAuditFix(ctx context.Context, repo, lock, destino string) ([]github.ArquivoNovo, string, error) {
	dir := path.Dir(lock)
	pkgCaminho := path.Join(dir, "package.json")
	pkg, err := f.GH.Arquivo(repo, pkgCaminho, destino)
	if err != nil || pkg == nil {
		return nil, "", fmt.Errorf("não achei %s em %s", pkgCaminho, destino)
	}
	antes, err := f.GH.Arquivo(repo, lock, destino)
	if err != nil || antes == nil {
		return nil, "", fmt.Errorf("não achei %s em %s", lock, destino)
	}
	tmp, err := os.MkdirTemp("", "eqa-npm-")
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	if err := os.WriteFile(filepath.Join(tmp, "package.json"), pkg, 0o600); err != nil {
		return nil, "", err
	}
	if err := os.WriteFile(filepath.Join(tmp, "package-lock.json"), antes, 0o600); err != nil {
		return nil, "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Minute)
	defer cancel()
	npm := func(args ...string) []byte {
		// #nosec G204 -- sem shell; argumentos fixos
		cmd := exec.CommandContext(ctx, "npm", append(args, "--package-lock-only", "--ignore-scripts", "--no-fund")...)
		cmd.Dir = tmp
		out, _ := cmd.Output() // npm sai com 1 quando ainda sobra vulnerabilidade; o que importa são os arquivos
		return out
	}
	ler := func(n string) []byte {
		b, _ := os.ReadFile(filepath.Join(tmp, n)) // #nosec G304 -- pasta temporária nossa
		return b
	}

	npm("audit", "fix")
	nota := ""
	if restam := f.vulnsAltas(npm); len(restam) > 0 {
		// o que sobra costuma ser dependência indireta presa por um pacote do projeto (ex.: effect dentro do prisma).
		// Em vez de subir o pacote do projeto de versão maior (que quebra a API), força só a dependência
		// indireta para a versão corrigida com "overrides" do npm.
		var pj0 struct {
			Deps map[string]string `json:"dependencies"`
		}
		_ = json.Unmarshal(pkg, &pj0)
		ov := map[string]string{}
		for nome, faixa := range restam {
			if _, direta := pj0.Deps[nome]; direta {
				continue // pacote do próprio projeto: o override conflitaria com a versão declarada
			}
			if v := f.versaoCorrigida(ctx, tmp, nome, faixa); v != "" {
				ov[nome] = "^" + v
			}
		}
		if len(ov) == 0 {
			return f.npmVersaoMaior(npm, ler, tmp, pkg, antes, lock, pkgCaminho, restam)
		}
		// npm pkg set mantém a ordem e a formatação do package.json do projeto
		var lista []string
		args := []string{"pkg", "set"}
		for _, n := range chaves(ov) {
			lista = append(lista, n+" "+ov[n])
			args = append(args, "overrides."+n+"="+ov[n])
		}
		// #nosec G204 -- sem shell; nomes e versões validados por reNomeNpm/reVersaoNpm
		set := exec.CommandContext(ctx, "npm", args...)
		set.Dir = tmp
		if out, err := set.CombinedOutput(); err != nil {
			return nil, "", fmt.Errorf("npm pkg set: %v: %s", err, strings.TrimSpace(string(out)))
		}
		npm("install")
		if ainda := f.vulnsAltas(npm); len(ainda) > 0 {
			// o pacote vulnerável não tem versão corrigida (ex.: extract-zip): só sai trocando de versão o
			// pacote do projeto que o puxa
			return f.npmVersaoMaior(npm, ler, tmp, pkg, antes, lock, pkgCaminho, ainda)
		}
		nota = "**Dependências indiretas forçadas para a versão corrigida** (`overrides` no package.json), sem trocar a versão dos pacotes do projeto: `" +
			strings.Join(lista, "`, `") + "`. A esteira deste PR compila e testa com elas antes do merge."
	}
	depois := ler("package-lock.json")
	if bytes.Equal(antes, depois) || len(depois) == 0 {
		return nil, "", errors.New("o npm não conseguiu atualizar o lockfile: atualize os pacotes à mão")
	}
	arqs := []github.ArquivoNovo{{Caminho: lock, Conteudo: string(depois)}}
	if pkg2 := ler("package.json"); len(pkg2) > 0 && !bytes.Equal(pkg, pkg2) {
		arqs = append(arqs, github.ArquivoNovo{Caminho: pkgCaminho, Conteudo: string(pkg2)})
	}
	return arqs, nota, nil
}

// npmVersaoMaior: último recurso, a partir dos arquivos originais, "npm audit fix --force" (sobe de versão
// maior o pacote do projeto que puxa a dependência vulnerável). Só vale se zerar as altas e críticas; o PR
// avisa quais pacotes mudaram de versão maior, e a esteira testa antes do merge.
func (f *Fabrica) npmVersaoMaior(npm func(args ...string) []byte, ler func(string) []byte, tmp string, pkg, antes []byte, lock, pkgCaminho string, restam map[string]string) ([]github.ArquivoNovo, string, error) {
	if err := os.WriteFile(filepath.Join(tmp, "package.json"), pkg, 0o600); err != nil {
		return nil, "", err
	}
	if err := os.WriteFile(filepath.Join(tmp, "package-lock.json"), antes, 0o600); err != nil {
		return nil, "", err
	}
	npm("audit", "fix", "--force")
	if ainda := f.vulnsAltas(npm); len(ainda) > 0 {
		return nil, "", fmt.Errorf("sem versão corrigida publicada para %s, nem subindo os pacotes do projeto: troque o pacote à mão", strings.Join(chaves(ainda), ", "))
	}
	pkg2, depois := ler("package.json"), ler("package-lock.json")
	if bytes.Equal(antes, depois) || len(depois) == 0 {
		return nil, "", errors.New("o npm não conseguiu atualizar o lockfile: atualize os pacotes à mão")
	}
	var a, b struct {
		Deps map[string]string `json:"dependencies"`
		Dev  map[string]string `json:"devDependencies"`
	}
	_ = json.Unmarshal(pkg, &a)
	_ = json.Unmarshal(pkg2, &b)
	var mud []string
	for _, par := range [][2]map[string]string{{a.Deps, b.Deps}, {a.Dev, b.Dev}} {
		for n, v := range par[1] {
			if par[0][n] != v {
				mud = append(mud, fmt.Sprintf("%s %s → %s", n, par[0][n], v))
			}
		}
	}
	sort.Strings(mud)
	nota := "⚠️ **Versão maior:** " + strings.Join(chaves(restam), ", ") + " não tem versão corrigida que caiba no pacote atual, então este PR sobe `" +
		strings.Join(mud, "`, `") + "`. Pode haver mudança de API: confira o changelog e o resultado da esteira antes do merge."
	arqs := []github.ArquivoNovo{{Caminho: lock, Conteudo: string(depois)}}
	if len(pkg2) > 0 && !bytes.Equal(pkg, pkg2) {
		arqs = append(arqs, github.ArquivoNovo{Caminho: pkgCaminho, Conteudo: string(pkg2)})
	}
	return arqs, nota, nil
}

// reVercel lê projeto e time do endereço do deploy: <projeto>-<hash>-<time>.vercel.app
var reVercel = regexp.MustCompile(`^https://([a-z0-9-]+?)-[a-z0-9]{9}-([a-z0-9-]+)\.vercel\.app`)

// publicarVercel cria o deploy pela API da Vercel com o token do dono: o mesmo commit, sem o bloqueio
// de autor que vale para o deploy disparado pelo push.
func (f *Fabrica) publicarVercel(ctx context.Context, repo string, d *resultadoDiag) (string, error) {
	m := reVercel.FindStringSubmatch(d.urlDeploy)
	if m == nil {
		return "", fmt.Errorf("não reconheci o projeto da Vercel em %q", d.urlDeploy)
	}
	projeto, time := m[1], m[2]
	info, err := f.GH.Repo(repo)
	if err != nil {
		return "", err
	}
	ref := strings.TrimPrefix(d.ref, "refs/heads/")
	if ref == "" {
		ref = info.BranchPadrao
	}
	corpo, _ := json.Marshal(map[string]any{"name": projeto, "project": projeto, "target": "production",
		"gitSource": map[string]any{"type": "github", "repoId": info.ID, "ref": ref}})
	q, err := http.NewRequestWithContext(ctx, "POST", "https://api.vercel.com/v13/deployments?forceNew=1&slug="+time, bytes.NewReader(corpo))
	if err != nil {
		return "", err
	}
	q.Header.Set("Authorization", "Bearer "+f.tokenVercel())
	q.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(q) // #nosec G704 -- destino fixo: API da Vercel
	if err != nil {
		return "", err
	}
	defer func() { _ = res.Body.Close() }()
	var out struct {
		URL  string `json:"url"`
		Erro struct {
			Mensagem string `json:"message"`
		} `json:"error"`
	}
	_ = json.NewDecoder(res.Body).Decode(&out)
	if res.StatusCode >= 300 {
		return "", fmt.Errorf("Vercel %d: %s", res.StatusCode, out.Erro.Mensagem)
	}
	return "https://" + out.URL, nil
}

// ---------- token da Vercel: colado no painel, guardado só no servidor ----------

func (f *Fabrica) arqVercel() string { return filepath.Join(f.Pasta, "vercel.token") }

func (f *Fabrica) tokenVercel() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Vercel == "" {
		if b, err := os.ReadFile(f.arqVercel()); err == nil {
			f.Vercel = strings.TrimSpace(string(b))
		}
	}
	return f.Vercel
}

var reTokenVercel = regexp.MustCompile(`^[A-Za-z0-9_-]{16,200}$`)

// conectarVercel confere o token na própria Vercel antes de guardar (0600, na pasta do painel).
func (f *Fabrica) conectarVercel(w http.ResponseWriter, r *http.Request) {
	var c struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&c); err != nil || !reTokenVercel.MatchString(strings.TrimSpace(c.Token)) {
		http.Error(w, "token inválido", http.StatusBadRequest)
		return
	}
	tok := strings.TrimSpace(c.Token)
	q, err := http.NewRequestWithContext(r.Context(), "GET", "https://api.vercel.com/v2/user", nil)
	if err != nil {
		falhar(w, err)
		return
	}
	q.Header.Set("Authorization", "Bearer "+tok)
	res, err := http.DefaultClient.Do(q) // #nosec G704 -- destino fixo: API da Vercel
	if err != nil {
		falhar(w, err)
		return
	}
	defer func() { _ = res.Body.Close() }()
	var u struct {
		User struct {
			Username string `json:"username"`
		} `json:"user"`
	}
	_ = json.NewDecoder(res.Body).Decode(&u)
	if res.StatusCode != http.StatusOK {
		falhar(w, errors.New("a Vercel recusou esse token"))
		return
	}
	if err := os.MkdirAll(f.Pasta, 0o700); err != nil {
		falhar(w, err)
		return
	}
	if err := os.WriteFile(f.arqVercel(), []byte(tok), 0o600); err != nil {
		falhar(w, err)
		return
	}
	f.mu.Lock()
	f.Vercel = tok
	f.mu.Unlock()
	responder(w, map[string]string{"conta": u.User.Username})
}

// CIAntigo: o ci.yml da branch padrão ainda é o de antes da esteira.
const CIAntigo = "ci-antigo"

// prEsteiraAberto devolve o PR aberto da esteira e se o esteira-ok do head dele está verde.
func (f *Fabrica) prEsteiraAberto(repo string) (*github.PR, bool) {
	prs, err := f.GH.PRsDaBranch(repo, branchEsteira)
	if err != nil {
		return nil, false
	}
	for i := range prs {
		if prs[i].Estado != "open" {
			continue
		}
		pr := &prs[i]
		checks, err := f.GH.Checks(repo, pr.Head.Sha)
		if err != nil {
			return pr, false
		}
		for _, c := range checks {
			if c.Nome == "esteira-ok" && c.Status == "completed" && c.Resultado == "success" {
				return pr, true
			}
		}
		return pr, false
	}
	return nil, false
}

// vulnsAltas devolve os pacotes com vulnerabilidade alta/crítica própria (não só "depende de outro
// vulnerável") nas dependências de produção, com a faixa vulnerável de cada um.
func (f *Fabrica) vulnsAltas(npm func(args ...string) []byte) map[string]string {
	var rel struct {
		Vulns map[string]struct {
			Severidade string            `json:"severity"`
			Via        []json.RawMessage `json:"via"`
		} `json:"vulnerabilities"`
	}
	_ = json.Unmarshal(npm("audit", "--omit=dev", "--json"), &rel)
	out := map[string]string{}
	for nome, v := range rel.Vulns {
		for _, via := range v.Via {
			var adv struct {
				Severidade string `json:"severity"`
				Faixa      string `json:"range"`
			}
			if json.Unmarshal(via, &adv) != nil || adv.Faixa == "" {
				continue // via em texto: só depende de outro pacote vulnerável
			}
			if adv.Severidade == "high" || adv.Severidade == "critical" {
				out[nome] = adv.Faixa
			}
		}
	}
	return out
}

var (
	reNomeNpm   = regexp.MustCompile(`^(@[a-z0-9][a-z0-9._~-]*/)?[a-z0-9][a-z0-9._~-]*$`)
	reVersaoNpm = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+[0-9A-Za-z.+-]*$`)
	reTeto      = regexp.MustCompile(`(<=?)\s*([0-9]+\.[0-9]+\.[0-9]+[0-9A-Za-z.+-]*)\s*$`)
)

// versaoCorrigida acha a menor versão publicada acima da faixa vulnerável ("<8.0.0", "<=3.22.0").
func (f *Fabrica) versaoCorrigida(ctx context.Context, dir, nome, faixa string) string {
	if i := strings.LastIndex(faixa, "||"); i >= 0 {
		faixa = faixa[i+2:]
	}
	m := reTeto.FindStringSubmatch(faixa)
	if m == nil || !reNomeNpm.MatchString(nome) || !reVersaoNpm.MatchString(m[2]) {
		return ""
	}
	op := ">="
	if m[1] == "<=" {
		op = ">"
	}
	// #nosec G204 -- sem shell; nome e versão validados pelas expressões acima
	cmd := exec.CommandContext(ctx, "npm", "view", nome+"@"+op+m[2], "version", "--json")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	var lista []string
	if json.Unmarshal(out, &lista) != nil {
		var uma string
		if json.Unmarshal(out, &uma) != nil {
			return ""
		}
		lista = []string{uma}
	}
	for _, v := range lista { // o npm lista em ordem crescente
		if reVersaoNpm.MatchString(v) && !strings.Contains(v, "-") {
			return v
		}
	}
	return ""
}

func chaves[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// moverParaProducao passa para "dependencies" as ferramentas de desenvolvimento que a imagem usa ao subir.
func (f *Fabrica) moverParaProducao(ctx context.Context, repo, dir, ref string, ferramentas []string) ([]github.ArquivoNovo, string, error) {
	pkgCaminho, lockCaminho := path.Join(dir, "package.json"), path.Join(dir, "package-lock.json")
	pkg, err := f.GH.Arquivo(repo, pkgCaminho, ref)
	if err != nil || pkg == nil {
		return nil, "", fmt.Errorf("não achei %s em %s", pkgCaminho, ref)
	}
	var pj struct {
		Dev map[string]string `json:"devDependencies"`
	}
	_ = json.Unmarshal(pkg, &pj)
	var mover []string
	for _, t := range ferramentas {
		if _, ok := pj.Dev[t]; ok && reNomeNpm.MatchString(t) {
			mover = append(mover, t)
		}
	}
	if len(mover) == 0 {
		return nil, "", nil
	}
	lock, err := f.GH.Arquivo(repo, lockCaminho, ref)
	if err != nil || lock == nil {
		return nil, "", fmt.Errorf("não achei %s em %s", lockCaminho, ref)
	}
	tmp, err := os.MkdirTemp("", "eqa-pkg-")
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	if err := os.WriteFile(filepath.Join(tmp, "package.json"), pkg, 0o600); err != nil {
		return nil, "", err
	}
	if err := os.WriteFile(filepath.Join(tmp, "package-lock.json"), lock, 0o600); err != nil {
		return nil, "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Minute)
	defer cancel()
	rodar := func(args ...string) error {
		// #nosec G204 -- sem shell; nomes validados por reNomeNpm, versões vindas do próprio package.json
		cmd := exec.CommandContext(ctx, "npm", args...)
		cmd.Dir = tmp
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("npm %s: %v: %s", args[0], err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	for _, t := range mover {
		v := pj.Dev[t]
		if strings.ContainsAny(v, " \n\t") {
			return nil, "", fmt.Errorf("versão estranha de %s no package.json", t)
		}
		if err := rodar("pkg", "set", "dependencies."+t+"="+v); err != nil {
			return nil, "", err
		}
		if err := rodar("pkg", "delete", "devDependencies."+t); err != nil {
			return nil, "", err
		}
	}
	if err := rodar("install", "--package-lock-only", "--ignore-scripts", "--no-fund", "--no-audit"); err != nil {
		return nil, "", err
	}
	novoPkg, _ := os.ReadFile(filepath.Join(tmp, "package.json"))       // #nosec G304 -- pasta temporária nossa
	novoLock, _ := os.ReadFile(filepath.Join(tmp, "package-lock.json")) // #nosec G304 -- pasta temporária nossa
	return []github.ArquivoNovo{{Caminho: pkgCaminho, Conteudo: string(novoPkg)}, {Caminho: lockCaminho, Conteudo: string(novoLock)}},
		"`" + strings.Join(mover, "`, `") + "` passa(m) para as dependências de produção: a imagem usa ao subir (ex.: migrations) e a poda não pode tirar", nil
}
