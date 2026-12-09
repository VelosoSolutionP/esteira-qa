// eqa: Esteira QA. Saída 0 = ok/aprovado, 1 = barrado, 2 = erro (mesmo contrato do "pe esteira conferir").
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/VelosoSolutionP/esteira-qa/internal/api"
	"github.com/VelosoSolutionP/esteira-qa/internal/azure"
	"github.com/VelosoSolutionP/esteira-qa/internal/bi"
	"github.com/VelosoSolutionP/esteira-qa/internal/ci"
	"github.com/VelosoSolutionP/esteira-qa/internal/config"
	"github.com/VelosoSolutionP/esteira-qa/internal/fabrica"
	"github.com/VelosoSolutionP/esteira-qa/internal/gancho"
	"github.com/VelosoSolutionP/esteira-qa/internal/github"
	"github.com/VelosoSolutionP/esteira-qa/internal/gitlab"
	"github.com/VelosoSolutionP/esteira-qa/internal/importar"
	"github.com/VelosoSolutionP/esteira-qa/internal/nucleo"
	"github.com/VelosoSolutionP/esteira-qa/internal/painel"
	"github.com/VelosoSolutionP/esteira-qa/internal/portao"
	"github.com/VelosoSolutionP/esteira-qa/internal/relatorio"
)

var versao = "0.1.0-dev"

const (
	codOk      = 0
	codBarrado = 1
	codErro    = 2
)

// barrado é um erro que vira código 1 (decisão, não falha da ferramenta).
type barrado struct{ msg string }

func (b barrado) Error() string { return b.msg }

func main() {
	err := executar(os.Args[1:], os.Stdin, os.Stdout)
	var b barrado
	switch {
	case err == nil:
		os.Exit(codOk)
	case errors.As(err, &b):
		if b.msg != "" {
			fmt.Fprintln(os.Stderr, b.msg)
		}
		os.Exit(codBarrado)
	default:
		fmt.Fprintln(os.Stderr, "eqa:", err)
		os.Exit(codErro)
	}
}

const ajuda = `eqa — Esteira QA: validação com evidência e portão de qualidade para a esteira.

Preparar
  eqa iniciar [--projeto nome]                  cria qa.ini e .qa/
  eqa rodada nova [--titulo T] [--fonte F] [--ambiente E]
  eqa rodada status | listar

Planejar (idempotente: repetir não duplica)
  eqa requisito --texto T [--origem O] [--ausencia]
  eqa risco --texto T --impacto 1-3 --probabilidade 1-3 [--req REQ-001,...]
  eqa cenario --titulo T [--tipo] [--camada] [--req ...] [--risco ...] [--chave K] [--passo P]... [--esperado E]
  eqa plano arquivo.json                        requisitos, riscos e cenários de uma vez

Executar e registrar
  eqa executar --cenario CEN-001 --status passou|falhou|bloqueado|pulado [--evidencia arq]... [--config C] [--notas N]
  eqa importar trx|junit|gotest|playwright|jest|vitest|rspec|dart|cargo|comando arquivo... [--config C] [--camada C] [--sem-criar]
  eqa api spec.json...                          runner HTTP declarativo
  eqa achado --tipo defeito|risco|duvida|melhoria|ambiente --titulo T [--execucao EXE-001]...
             [--severidade critica|alta|media|baixa --prioridade P1|P2|P3 --just-severidade J --just-prioridade J
              --esperado E --obtido O] [--seguranca] [--referencia R]
  eqa fechar ACH-001 --motivo M

Decidir e publicar
  eqa portao [--formato auto|texto|json|github|gitlab|azure] [--relatorio pasta]   0 aprovado, 1 barrado, 2 erro
  eqa relatorio [--saida pasta]
  eqa auditar [--publicado metrics.json]
  eqa exportar junit arquivo.xml                para o painel de testes do GitLab/Azure
  eqa enviar --painel URL                       envia a rodada ao painel central (token em EQA_TOKEN)
  eqa servir [--endereco :8160] [--dados pasta] [--zest bin]  API do painel (+ fábrica e BI com GITHUB_TOKEN)
  eqa esteira gerar [--pasta .] [--sistemas linux,windows] [--zest bin]  imprime a esteira completa (ci.yml) de uma pasta

Claude Code
  eqa gancho pre | parada                       hooks PreToolUse e Stop

Globais: --ini qa.ini  --rodada ID  --json
`

type comum struct {
	cfgArq string
	rodada string
	json   bool
}

func (c *comum) registrar(fs *flag.FlagSet) {
	fs.StringVar(&c.cfgArq, "ini", "", "arquivo de configuração (padrão qa.ini)")
	fs.StringVar(&c.rodada, "rodada", "", "ID da rodada (padrão: a atual)")
	fs.BoolVar(&c.json, "json", false, "saída em JSON")
}

func (c *comum) config() (*config.Config, error) { return config.Carregar(c.cfgArq) }

func (c *comum) sessao() (*nucleo.Sessao, *config.Config, error) {
	cfg, err := c.config()
	if err != nil {
		return nil, nil, err
	}
	s, err := nucleo.Abrir(cfg.PastaEstado, c.rodada)
	return s, cfg, err
}

type lista []string

func (l *lista) String() string { return strings.Join(*l, ",") }
func (l *lista) Set(v string) error {
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			*l = append(*l, p)
		}
	}
	return nil
}

type multi []string // não divide por vírgula (passos, evidências com vírgula no nome)

func (m *multi) String() string     { return strings.Join(*m, "\n") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

// analisar aceita flags depois dos argumentos posicionais (eqa importar trx a.trx --config x).
func analisar(fs *flag.FlagSet, args []string) ([]string, error) {
	fs.SetOutput(io.Discard)
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, nil
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

func imprimir(w io.Writer, comoJSON bool, v any, texto string) {
	if comoJSON {
		_ = json.NewEncoder(w).Encode(v) // saída padrão: sem a quem reportar falha de escrita
		return
	}
	fmt.Fprintln(w, texto)
}

func criado(r nucleo.Resultado) string {
	if r.Criado {
		return r.ID + " criado"
	}
	return r.ID + " já existia (nada mudou)"
}

func executar(args []string, in io.Reader, out io.Writer) error {
	if len(args) == 0 || args[0] == "ajuda" || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(out, ajuda)
		return nil
	}
	cmd, resto := args[0], args[1:]
	var c comum
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	c.registrar(fs)

	switch cmd {
	case "versao", "--version":
		fmt.Fprintln(out, "eqa", versao)
		return nil

	case "iniciar":
		projeto := fs.String("projeto", "", "nome do projeto")
		if _, err := analisar(fs, resto); err != nil {
			return err
		}
		arq := c.cfgArq
		if arq == "" {
			arq = config.ArquivoPadrao
		}
		if *projeto == "" {
			wd, _ := os.Getwd()
			*projeto = filepath.Base(wd)
		}
		if _, err := os.Stat(arq); err == nil {
			fmt.Fprintln(out, arq, "já existe; mantido")
		} else if err := os.WriteFile(arq, []byte(strings.ReplaceAll(config.Modelo, "{{projeto}}", *projeto)), 0o600); err != nil { // #nosec G703 -- caminho informado por quem roda a CLI
			return err
		} else {
			fmt.Fprintln(out, arq, "criado: declare os ambientes e a política do portão")
		}
		cfg, err := config.Carregar(arq)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(cfg.PastaEstado, 0o750); err != nil {
			return err
		}
		// relatórios gerados não vão para o Git; o registro e as evidências podem ir (são a prova)
		return os.WriteFile(filepath.Join(cfg.PastaEstado, ".gitattributes"), []byte("evidencias/** binary -diff\n*.jsonl -diff merge=union\n"), 0o600)

	case "rodada":
		if len(resto) == 0 {
			return errors.New("use: eqa rodada nova | status | listar")
		}
		sub := resto[0]
		titulo := fs.String("titulo", "", "título")
		fonte := fs.String("fonte", "", "origem (issue, documento, PR)")
		amb := fs.String("ambiente", "", "ambiente do qa.ini")
		if _, err := analisar(fs, resto[1:]); err != nil {
			return err
		}
		cfg, err := c.config()
		if err != nil {
			return err
		}
		switch sub {
		case "nova":
			ctx := ci.Detectar(os.Getenv)
			r := nucleo.Rodada{Titulo: *titulo, Fonte: *fonte, Ambiente: *amb, Commit: ctx.Commit, Branch: ctx.Branch}
			if r.Commit == "" {
				r.Commit = git("rev-parse", "HEAD")
				r.Branch = git("rev-parse", "--abbrev-ref", "HEAD")
			}
			if r.Titulo == "" {
				r.Titulo = strings.TrimSpace("CI " + r.Branch + " " + curto(r.Commit))
			}
			if *amb != "" {
				if _, ok := cfg.Ambiente(*amb); !ok {
					return fmt.Errorf("ambiente %q não está no qa.ini", *amb)
				}
			}
			s, err := nucleo.NovaRodada(cfg.PastaEstado, r)
			if err != nil {
				return err
			}
			imprimir(out, c.json, s.Estado.Rodada, "rodada "+s.Estado.Rodada.ID+" aberta")
			return nil
		case "status":
			s, err := nucleo.Abrir(cfg.PastaEstado, c.rodada)
			if err != nil {
				return err
			}
			d := portao.Avaliar(cfg.Portao, s.Estado, s.Auditar(""))
			if c.json {
				return json.NewEncoder(out).Encode(d)
			}
			fmt.Fprint(out, ci.Texto(d))
			proximos(out, s.Estado, d.Metricas)
			return nil
		case "listar":
			ids := nucleo.ListarRodadas(cfg.PastaEstado)
			imprimir(out, c.json, ids, strings.Join(ids, "\n"))
			return nil
		}
		return fmt.Errorf("subcomando desconhecido: rodada %s", sub)

	case "requisito":
		texto := fs.String("texto", "", "texto do requisito")
		origem := fs.String("origem", "", "de onde veio")
		aus := fs.Bool("ausencia", false, "requisito de \"não deve acontecer\"")
		if _, err := analisar(fs, resto); err != nil {
			return err
		}
		s, _, err := c.sessao()
		if err != nil {
			return err
		}
		r, err := s.AdicionarRequisito(nucleo.Requisito{Texto: *texto, Origem: *origem, Ausencia: *aus})
		if err != nil {
			return err
		}
		imprimir(out, c.json, r, criado(r))
		return nil

	case "risco":
		texto := fs.String("texto", "", "descrição")
		imp := fs.String("impacto", "", "1-3 ou baixo/medio/alto")
		prob := fs.String("probabilidade", "", "1-3 ou baixa/media/alta")
		var reqs lista
		fs.Var(&reqs, "req", "requisitos afetados")
		if _, err := analisar(fs, resto); err != nil {
			return err
		}
		s, _, err := c.sessao()
		if err != nil {
			return err
		}
		r, err := s.AdicionarRisco(nucleo.Risco{Texto: *texto, Impacto: nivel(*imp), Probabilidade: nivel(*prob), RequisitoIDs: reqs})
		if err != nil {
			return err
		}
		imprimir(out, c.json, r, criado(r))
		return nil

	case "cenario":
		titulo := fs.String("titulo", "", "título")
		tipo := fs.String("tipo", "funcional", "funcional, negativo, borda, seguranca, regressao, e2e")
		camada := fs.String("camada", "", "unidade, api, web, mobile, manual")
		chave := fs.String("chave", "", "classe::nome do teste automatizado que executa este cenário")
		esperado := fs.String("esperado", "", "resultado esperado")
		var reqs, riscos lista
		var passos multi
		fs.Var(&reqs, "req", "requisitos")
		fs.Var(&riscos, "risco", "riscos mitigados")
		fs.Var(&passos, "passo", "passo (repita)")
		if _, err := analisar(fs, resto); err != nil {
			return err
		}
		s, _, err := c.sessao()
		if err != nil {
			return err
		}
		r, err := s.AdicionarCenario(nucleo.Cenario{Titulo: *titulo, Tipo: *tipo, Camada: *camada, Chave: *chave,
			Esperado: *esperado, Passos: passos, RequisitoIDs: reqs, RiscoIDs: riscos, Automatizado: *chave != ""})
		if err != nil {
			return err
		}
		imprimir(out, c.json, r, criado(r))
		return nil

	case "plano":
		pos, err := analisar(fs, resto)
		if err != nil || len(pos) != 1 {
			return errors.New("use: eqa plano arquivo.json")
		}
		s, _, err := c.sessao()
		if err != nil {
			return err
		}
		res, err := aplicarPlano(s, pos[0])
		if err != nil {
			return err
		}
		imprimir(out, c.json, res, fmt.Sprintf("plano aplicado: %d requisito(s), %d risco(s), %d cenário(s) novos", res["requisitos"], res["riscos"], res["cenarios"]))
		return nil

	case "executar":
		cen := fs.String("cenario", "", "CEN-001")
		st := fs.String("status", "", "passou, falhou, bloqueado, pulado")
		cfgx := fs.String("config", "", "configuração (navegador, dispositivo)")
		notas := fs.String("notas", "", "observações; obrigatório para bloqueado/pulado")
		var evs multi
		fs.Var(&evs, "evidencia", "arquivo de evidência (repita)")
		if _, err := analisar(fs, resto); err != nil {
			return err
		}
		s, _, err := c.sessao()
		if err != nil {
			return err
		}
		r, err := s.RegistrarExecucao(nucleo.NovaExecucao{CenarioID: *cen, Status: nucleo.Status(*st), Config: *cfgx, Notas: *notas, Arquivos: expandir(evs)})
		if err != nil {
			return err
		}
		imprimir(out, c.json, r, criado(r))
		return nil

	case "importar":
		cfgx := fs.String("config", "", "configuração das execuções (ex.: linux-x64, chromium)")
		camada := fs.String("camada", "", "camada dos cenários criados")
		semCriar := fs.Bool("sem-criar", false, "não criar cenários para testes desconhecidos")
		pos, err := analisar(fs, resto)
		if err != nil || len(pos) < 2 {
			return errors.New("use: eqa importar trx|junit|gotest|playwright|jest|vitest|rspec|dart|cargo|comando arquivo...")
		}
		s, _, err := c.sessao()
		if err != nil {
			return err
		}
		arqs := expandir(pos[1:])
		if len(arqs) == 0 {
			return fmt.Errorf("nenhum arquivo encontrado em %v", pos[1:])
		}
		var total importar.Resumo
		for _, a := range arqs {
			r, err := importar.Importar(s, a, importar.Opcoes{Formato: pos[0], Config: *cfgx, Camada: *camada, CriarCenarios: !*semCriar})
			if err != nil {
				return err
			}
			total.Casos += r.Casos
			total.Novas += r.Novas
			total.Repetidas += r.Repetidas
			total.Criados += r.Criados
			total.SemCenario = append(total.SemCenario, r.SemCenario...)
		}
		txt := fmt.Sprintf("%d teste(s) em %d arquivo(s): %d execução(ões) nova(s), %d repetida(s), %d cenário(s) criado(s)", total.Casos, len(arqs), total.Novas, total.Repetidas, total.Criados)
		if n := len(total.SemCenario); n > 0 {
			txt += fmt.Sprintf("; %d sem cenário (ignorados)", n)
		}
		imprimir(out, c.json, total, txt)
		return nil

	case "api":
		pos, err := analisar(fs, resto)
		if err != nil || len(pos) == 0 {
			return errors.New("use: eqa api spec.json...")
		}
		s, cfg, err := c.sessao()
		if err != nil {
			return err
		}
		var todos []api.ResultadoCenario
		for _, sp := range expandir(pos) {
			r, err := api.Runner{Cfg: cfg}.Executar(s, sp)
			todos = append(todos, r...)
			if err != nil {
				return fmt.Errorf("%s: %w", sp, err)
			}
		}
		if c.json {
			return json.NewEncoder(out).Encode(todos)
		}
		for _, r := range todos {
			fmt.Fprintf(out, "%-10s %s  %s (%d requisição(ões))\n", r.Status, r.Execucao, r.Cenario, len(r.Trocas))
		}
		return nil

	case "achado":
		var a nucleo.Achado
		tipo := fs.String("tipo", "", "defeito, risco, duvida, melhoria, ambiente")
		fs.StringVar(&a.Titulo, "titulo", "", "")
		fs.StringVar(&a.Descricao, "descricao", "", "")
		fs.StringVar(&a.Severidade, "severidade", "", "")
		fs.StringVar(&a.Prioridade, "prioridade", "", "")
		fs.StringVar(&a.JustSeveridade, "just-severidade", "", "")
		fs.StringVar(&a.JustPrioridade, "just-prioridade", "", "")
		fs.StringVar(&a.Esperado, "esperado", "", "")
		fs.StringVar(&a.Obtido, "obtido", "", "")
		fs.StringVar(&a.Referencia, "referencia", "", "")
		fs.BoolVar(&a.Seguranca, "seguranca", false, "")
		var exe, cen, req lista
		fs.Var(&exe, "execucao", "")
		fs.Var(&cen, "cenario", "")
		fs.Var(&req, "req", "")
		if _, err := analisar(fs, resto); err != nil {
			return err
		}
		a.Tipo, a.ExecucaoIDs, a.CenarioIDs, a.RequisitoIDs = nucleo.TipoAchado(*tipo), exe, cen, req
		a.Prioridade = strings.ToUpper(a.Prioridade)
		s, _, err := c.sessao()
		if err != nil {
			return err
		}
		r, err := s.RegistrarAchado(a)
		if err != nil {
			return err
		}
		imprimir(out, c.json, r, criado(r))
		return nil

	case "fechar":
		motivo := fs.String("motivo", "", "por que foi fechado (corrigido em ..., não é defeito porque ...)")
		pos, err := analisar(fs, resto)
		if err != nil || len(pos) != 1 {
			return errors.New("use: eqa fechar ACH-001 --motivo M")
		}
		s, _, err := c.sessao()
		if err != nil {
			return err
		}
		if err := s.FecharAchado(pos[0], *motivo); err != nil {
			return err
		}
		fmt.Fprintln(out, pos[0], "fechado")
		return nil

	case "portao", "relatorio":
		formato := fs.String("formato", "auto", "auto, texto, json, github, gitlab, azure")
		saida := fs.String("relatorio", "", "gera também o relatório nesta pasta")
		fs.StringVar(saida, "saida", *saida, "pasta do relatório")
		if _, err := analisar(fs, resto); err != nil {
			return err
		}
		s, cfg, err := c.sessao()
		if err != nil {
			return err
		}
		d := portao.Avaliar(cfg.Portao, s.Estado, s.Auditar(""))
		if cmd == "relatorio" && *saida == "" {
			*saida = "qa-relatorio"
		}
		if *saida != "" {
			if err := relatorio.Gerar(s, d, *saida); err != nil {
				return err
			}
		}
		if cmd == "relatorio" {
			fmt.Fprintln(out, "relatório em", filepath.Join(*saida, "index.html"))
			return nil
		}
		if err := ci.Emitir(out, *formato, ci.Detectar(os.Getenv), d); err != nil {
			return err
		}
		if !d.Aprovado {
			return barrado{}
		}
		return nil

	case "auditar":
		pub := fs.String("publicado", "", "metrics.json publicado, para comparar com o recálculo")
		if _, err := analisar(fs, resto); err != nil {
			return err
		}
		s, _, err := c.sessao()
		if err != nil {
			return err
		}
		p := s.Auditar(*pub)
		if c.json {
			_ = json.NewEncoder(out).Encode(map[string]any{"cabeca": s.Livro.Cabeca(), "eventos": len(s.Livro.Eventos), "problemas": p})
		} else if len(p) == 0 {
			fmt.Fprintf(out, "✔ íntegra: %d eventos, %d execuções, cabeça %s\n", len(s.Livro.Eventos), len(s.Estado.Execucoes), s.Livro.Cabeca())
		} else {
			for _, x := range p {
				fmt.Fprintf(out, "✘ [%s] %s\n", x.Codigo, x.Mensagem)
			}
		}
		if len(p) > 0 {
			return barrado{}
		}
		return nil

	case "exportar":
		pos, err := analisar(fs, resto)
		if err != nil || len(pos) != 2 || pos[0] != "junit" {
			return errors.New("use: eqa exportar junit arquivo.xml")
		}
		s, _, err := c.sessao()
		if err != nil {
			return err
		}
		return exportarJUnit(s, pos[1])

	case "enviar":
		url := fs.String("painel", os.Getenv("EQA_PAINEL"), "URL do painel (ou EQA_PAINEL)")
		if _, err := analisar(fs, resto); err != nil {
			return err
		}
		s, cfg, err := c.sessao()
		if err != nil {
			return err
		}
		if *url == "" {
			return errors.New("informe --painel ou EQA_PAINEL")
		}
		if err := painel.Enviar(s, cfg.Projeto, *url, os.Getenv("EQA_TOKEN"), cfg.Portao); err != nil {
			return err
		}
		fmt.Fprintf(out, "rodada %s enviada ao painel (%s)\n", s.Estado.Rodada.ID, cfg.Projeto)
		return nil

	case "servir":
		end := fs.String("endereco", ":8160", "endereço de escuta")
		dados := fs.String("dados", "", "pasta com os projetos recebidos (padrão: só a .qa local)")
		zest := fs.String("zest", os.Getenv("EQA_ZEST"), "binário do gerador ZEST Pipeline (padrão: zest no PATH)")
		ambientes := fs.String("ambientes", "dev,hml,main", "ambientes da esteira, do mais baixo para o mais alto")
		if _, err := analisar(fs, resto); err != nil {
			return err
		}
		cfg, err := c.config()
		if err != nil {
			return err
		}
		srv := painel.Servidor{Dados: *dados, Local: cfg, Token: os.Getenv("EQA_TOKEN")}
		if fab := montarFabrica(*dados, cfg, *zest, *ambientes); fab != nil {
			if srv.Token == "" {
				return errors.New("com token do GitHub, o painel exige EQA_TOKEN (as rotas agem no GitHub)")
			}
			srv.Fab = fab
			fmt.Fprintf(out, "fábrica e BI ligados (GitHub), gerador do ZEST: %s\n", fab.Zest)
		}
		return srv.Escutar(*end)

	case "esteira": // eqa esteira gerar: a fábrica numa pasta local, sem GitHub
		if len(resto) > 0 && (resto[0] == "criar" || resto[0] == "proteger") {
			return esteiraRemota(fs, resto[0], resto[1:], out)
		}
		if len(resto) == 0 || resto[0] != "gerar" {
			return errors.New("use: eqa esteira gerar [--pasta .] [--plataforma github|gitlab|azure] [--sistemas linux,windows] [--zest bin] [--eqa-commit SHA] [--pe-commit SHA]\n" +
				"     eqa esteira criar|proteger --plataforma gitlab --projeto grupo/app [--url https://gitlab.com]      (token em GITLAB_TOKEN)\n" +
				"     eqa esteira criar|proteger --plataforma azure --organizacao org --projeto proj --repo app        (token em AZURE_DEVOPS_TOKEN)")
		}
		pasta := fs.String("pasta", ".", "repositório")
		sistemas := fs.String("sistemas", "linux,windows", "sistemas dos testes: linux, windows, macos")
		plataforma := fs.String("plataforma", "github", "github (.github/workflows/ci.yml), gitlab (.gitlab-ci.yml) ou azure (azure-pipelines.yml)")
		zest := fs.String("zest", os.Getenv("EQA_ZEST"), "gerador ZEST Pipeline (vazio: sem a base do ZEST)")
		eqaC := fs.String("eqa-commit", "main", "commit do eqa usado pelo portão")
		peC := fs.String("pe-commit", "componentes/esteira-promocao", "commit do pe usado pela promoção")
		if _, err := analisar(fs, resto[1:]); err != nil {
			return err
		}
		abs, err := filepath.Abs(*pasta)
		if err != nil {
			return err
		}
		e, err := fabrica.MontarPasta(context.Background(), fabrica.Pedido{Repo: filepath.Base(abs), Zest: *zest,
			EqaCommit: *eqaC, PeCommit: *peC, PeRepo: "VelosoSolutionP/proibido-entrada", Ambientes: []string{"dev", "hml", "main"},
			Sistemas: strings.Split(*sistemas, ","), PastaTemp: os.TempDir(), Plataforma: *plataforma}, *pasta)
		if err != nil {
			return err
		}
		for _, r := range e.Receitas {
			fmt.Fprintf(os.Stderr, "testes: %s → %s\n", r.Nome, r.Formato)
		}
		for _, a := range e.Avisos {
			fmt.Fprintf(os.Stderr, "aviso: %s\n", a)
		}
		fmt.Fprintf(os.Stderr, "arquivo: %s\n", e.Arquivo)
		_, err = io.WriteString(out, e.CI)
		return err

	case "sondar": // healthcheck sem curl (a imagem distroless não tem shell)
		pos, err := analisar(fs, resto)
		if err != nil || len(pos) != 1 {
			return errors.New("use: eqa sondar URL")
		}
		r, err := (&http.Client{Timeout: 5 * time.Second}).Get(pos[0]) // #nosec G704 -- healthcheck: a URL é a do próprio contêiner
		if err != nil {
			return err
		}
		_ = r.Body.Close()
		if r.StatusCode != http.StatusOK {
			return fmt.Errorf("%s respondeu %d", pos[0], r.StatusCode)
		}
		return nil

	case "gancho":
		if len(resto) == 0 {
			return errors.New("use: eqa gancho pre | parada")
		}
		if _, err := analisar(fs, resto[1:]); err != nil {
			return err
		}
		cfg, err := c.config()
		if err != nil {
			return err
		}
		switch resto[0] {
		case "pre":
			return gancho.PreFerramenta(cfg, in, out)
		case "parada":
			return gancho.Parada(cfg, in, out)
		}
		return fmt.Errorf("gancho desconhecido: %s", resto[0])
	}
	return fmt.Errorf("comando desconhecido %q (eqa ajuda)", cmd)
}

func nivel(s string) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "baixo", "baixa":
		return 1
	case "medio", "médio", "media", "média":
		return 2
	case "alto", "alta":
		return 3
	}
	return 0
}

// expandir resolve curingas também no Windows (onde o shell não expande).
func expandir(xs []string) []string {
	var out []string
	for _, x := range xs {
		if strings.ContainsAny(x, "*?[") {
			m, _ := filepath.Glob(x)
			out = append(out, m...)
			continue
		}
		out = append(out, x)
	}
	return out
}

func git(args ...string) string {
	b, err := exec.Command("git", args...).Output() // #nosec G204 -- comando fixo; argumentos são constantes do código
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func curto(s string) string {
	if len(s) > 7 {
		return s[:7]
	}
	return s
}

// proximos sugere o que falta, para retomar uma validação interrompida.
func proximos(w io.Writer, e *nucleo.Estado, m nucleo.Metricas) {
	var p []string
	for _, c := range m.Cenarios {
		if c.Status == nucleo.NaoExecutado {
			p = append(p, "executar "+c.ID+" ("+c.Titulo+")")
		}
	}
	for _, id := range m.FalhasSemTriagem {
		p = append(p, "classificar a falha de "+id+" com 'eqa achado'")
	}
	for _, r := range m.Requisitos {
		if r.Situacao == "sem_cenario" {
			p = append(p, "desenhar cenário para "+r.ID)
		}
	}
	if len(p) == 0 {
		return
	}
	fmt.Fprintln(w, "\nPróximos passos:")
	for i, x := range p {
		if i == 15 {
			fmt.Fprintf(w, "  … e mais %d\n", len(p)-15)
			break
		}
		fmt.Fprintln(w, "  -", x)
	}
}

// montarFabrica liga criar esteira, proteger e BI quando há token do GitHub (GITHUB_TOKEN, GH_TOKEN
// ou o login do gh). Sem token, o painel segue só com as rodadas enviadas por eqa enviar.
func montarFabrica(dados string, cfg *config.Config, zest, ambientes string) *painel.Fabrica {
	tok := os.Getenv("GITHUB_TOKEN")
	if tok == "" {
		tok = os.Getenv("GH_TOKEN")
	}
	if tok == "" {
		if b, err := exec.Command("gh", "auth", "token").Output(); err == nil {
			tok = strings.TrimSpace(string(b))
		}
	}
	if tok == "" {
		return nil
	}
	if zest == "" {
		zest, _ = exec.LookPath("zest")
	}
	pasta := filepath.Join(cfg.PastaEstado, "painel")
	if dados != "" {
		pasta = filepath.Join(dados, ".painel")
	}
	gh := github.Novo(tok)
	f := &painel.Fabrica{GH: gh, Zest: zest, Pasta: pasta, Vercel: os.Getenv("EQA_VERCEL_TOKEN"), EqaRepo: "VelosoSolutionP/esteira-qa",
		PeRepo: "VelosoSolutionP/proibido-entrada", PeRef: "componentes/esteira-promocao"}
	for _, a := range strings.Split(ambientes, ",") {
		if a = strings.TrimSpace(a); a != "" {
			f.Ambientes = append(f.Ambientes, a)
		}
	}
	f.Coletor = &bi.Coletor{GH: gh, Pasta: filepath.Join(pasta, "bi"), Extras: f.Registradas}
	return f
}

// esteiraRemota: a fábrica no GitLab e no Azure DevOps (o GitHub é pelo painel).
func esteiraRemota(fs *flag.FlagSet, acao string, args []string, out io.Writer) error {
	plataforma := fs.String("plataforma", "", "gitlab ou azure")
	projeto := fs.String("projeto", "", "GitLab: grupo/projeto · Azure: nome do projeto")
	urlGL := fs.String("url", os.Getenv("GITLAB_URL"), "GitLab: endereço da instância (padrão https://gitlab.com)")
	org := fs.String("organizacao", os.Getenv("AZURE_DEVOPS_ORG"), "Azure: organização (ou URL do Azure DevOps Server)")
	repo := fs.String("repo", "", "Azure: repositório")
	sistemas := fs.String("sistemas", "linux,windows", "sistemas dos testes")
	eqaC := fs.String("eqa-commit", "main", "commit do eqa usado pelo portão")
	peC := fs.String("pe-commit", "componentes/esteira-promocao", "commit do pe usado pela promoção")
	if _, err := analisar(fs, args); err != nil {
		return err
	}
	amb := []string{"dev", "hml", "main"}
	ped := fabrica.Pedido{EqaCommit: *eqaC, PeCommit: *peC, PeRepo: "VelosoSolutionP/proibido-entrada", Ambientes: amb,
		Sistemas: strings.Split(*sistemas, ","), PastaTemp: os.TempDir()}
	var passos []fabrica.Passo
	var cr *fabrica.Criacao
	var err error
	switch *plataforma {
	case fabrica.GitLab:
		tk := os.Getenv("GITLAB_TOKEN")
		if tk == "" || *projeto == "" {
			return errors.New("GitLab: defina GITLAB_TOKEN (escopo api) e --projeto grupo/projeto")
		}
		gl := gitlab.Novo(*urlGL, tk)
		if acao == "criar" {
			cr, err = fabrica.CriarGitLab(context.Background(), gl, *projeto, ped)
		} else {
			passos, err = fabrica.ProtegerGitLab(gl, *projeto, amb)
		}
	case fabrica.Azure:
		tk := os.Getenv("AZURE_DEVOPS_TOKEN")
		if tk == "" || *org == "" || *projeto == "" || *repo == "" {
			return errors.New("Azure: defina AZURE_DEVOPS_TOKEN (PAT: Code read/write/manage e Build read/execute), --organizacao, --projeto e --repo")
		}
		az := azure.Novo(*org, tk)
		if acao == "criar" {
			cr, err = fabrica.CriarAzure(context.Background(), az, *projeto, *repo, ped)
		} else {
			passos, err = fabrica.ProtegerAzure(az, *projeto, *repo, amb)
		}
	default:
		return errors.New("--plataforma gitlab ou azure (o GitHub é pelo painel: eqa servir)")
	}
	for _, p := range passos {
		fmt.Fprintf(out, "✓ %s: %s\n", p.Acao, p.Alvo)
	}
	if err != nil {
		return err
	}
	if cr != nil {
		for _, a := range cr.Esteira.Avisos {
			fmt.Fprintf(out, "aviso: %s\n", a)
		}
		fmt.Fprintf(out, "✓ esteira em %s, pedido #%d para %s: %s\n", cr.Esteira.Arquivo, cr.Numero, cr.Destino, cr.URL)
		fmt.Fprintln(out, "  depois do merge: eqa esteira proteger (mesmos parâmetros) trava o merge nos ambientes")
	}
	return nil
}
