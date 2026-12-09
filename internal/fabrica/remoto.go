package fabrica

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"

	"github.com/VelosoSolutionP/esteira-qa/internal/azure"
	"github.com/VelosoSolutionP/esteira-qa/internal/gitlab"
)

// BranchEsteira: onde a fábrica grava a esteira antes do MR/PR (a mesma em todas as plataformas).
const BranchEsteira = "esteira-qa/criar-esteira"

// Criacao: o que a fábrica entregou num GitLab ou Azure DevOps.
type Criacao struct {
	Esteira *Esteira `json:"esteira"`
	Numero  int      `json:"numero"` // !MR no GitLab, PR no Azure
	URL     string   `json:"url"`
	Destino string   `json:"destino"`
}

func arquivosDa(e *Esteira) [][2]string {
	arqs := [][2]string{{e.Arquivo, e.CI}}
	if !e.TemQaIni {
		arqs = append(arqs, [2]string{"qa.ini", e.QaIni})
	}
	return arqs
}

func descricao(e *Esteira, plataforma string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Esteira criada pela fábrica da Esteira QA (%s).\n\n", plataforma)
	b.WriteString("| Etapa | O que faz |\n|---|---|\n")
	fmt.Fprintf(&b, "| testes | a suíte de cada stack em %s |\n", strings.Join(e.Sistemas, " e "))
	b.WriteString("| segurança | Trivy: segredos, configuração e dependências |\n| imagens | cada Dockerfile construído e varrido pelo Trivy |\n")
	b.WriteString("| promoção | pe: nada pula dev → hml → main |\n| portão de QA | eqa: testes viram evidência; falha em um sistema só já barra |\n\n")
	if len(e.Receitas) > 0 {
		b.WriteString("Testes detectados:\n")
		for _, r := range e.Receitas {
			fmt.Fprintf(&b, "- %s\n", r.Nome)
		}
		b.WriteString("\n")
	}
	for _, a := range e.Avisos {
		fmt.Fprintf(&b, "> %s\n", a)
	}
	b.WriteString("\nNada muda no repositório até o merge deste pedido.\n")
	return b.String()
}

// destinoDe: o ambiente mais baixo que já existe; sem nenhum, a branch padrão.
func destinoDe(ambientes []string, existe func(string) bool, padrao string) string {
	for _, a := range ambientes {
		if existe(a) {
			return a
		}
	}
	return padrao
}

// CriarGitLab gera a esteira do projeto e abre o MR com ela. Nada muda até o merge.
func CriarGitLab(ctx context.Context, gl *gitlab.Cliente, projeto string, p Pedido) (*Criacao, error) {
	pr, err := gl.Projeto(projeto)
	if err != nil {
		return nil, err
	}
	if p.Tarball, err = gl.Codigo(projeto, pr.BranchPadrao); err != nil {
		return nil, fmt.Errorf("baixar código: %w", err)
	}
	p.Repo, p.Plataforma = projeto, GitLab
	e, err := Montar(ctx, p)
	if err != nil {
		return nil, err
	}
	destino := destinoDe(p.Ambientes, func(b string) bool { ok, _ := gl.ExisteBranch(projeto, b); return ok }, pr.BranchPadrao)
	var arqs []gitlab.Arquivo
	for _, a := range arquivosDa(e) {
		arqs = append(arqs, gitlab.Arquivo{Caminho: a[0], Conteudo: a[1]})
	}
	if _, err := gl.Commitar(projeto, BranchEsteira, destino, "ci: esteira com portão de QA (Esteira QA)", arqs); err != nil {
		return nil, fmt.Errorf("gravar a esteira: %w", err)
	}
	mr, err := gl.AbrirMR(projeto, BranchEsteira, destino, "Esteira com portão de QA", descricao(e, "GitLab CI"))
	if err != nil {
		return nil, fmt.Errorf("abrir o MR: %w", err)
	}
	return &Criacao{Esteira: e, Numero: mr.IID, URL: mr.URL, Destino: destino}, nil
}

// ProtegerGitLab (depois do merge da esteira): cria os ambientes que faltam, tira o push direto e o
// force push deles e exige pipeline verde para o merge.
func ProtegerGitLab(gl *gitlab.Cliente, projeto string, ambientes []string) ([]Passo, error) {
	pr, err := gl.Projeto(projeto)
	if err != nil {
		return nil, err
	}
	if !pr.Mantenedor() {
		return nil, fmt.Errorf("sua conta não é Maintainer de %s: peça a quem é para ativar a proteção", projeto)
	}
	var passos []Passo
	for _, a := range ambientes {
		if a == "main" || a == "master" {
			a = pr.BranchPadrao
		}
		ok, err := gl.ExisteBranch(projeto, a)
		if err != nil {
			return passos, err
		}
		if !ok {
			if err := gl.CriarBranch(projeto, a, pr.BranchPadrao); err != nil {
				return passos, fmt.Errorf("criar branch %s: %w", a, err)
			}
			passos = append(passos, Passo{"branch criada", a})
		}
		if err := gl.ProtegerBranch(projeto, a); err != nil {
			return passos, fmt.Errorf("proteger %s: %w", a, err)
		}
		passos = append(passos, Passo{"branch protegida (sem push direto nem force push)", a})
	}
	if err := gl.ExigirPipelineVerde(projeto); err != nil {
		return passos, fmt.Errorf("exigir pipeline verde: %w", err)
	}
	return append(passos, Passo{"merge só com pipeline verde", projeto}), nil
}

// CriarAzure gera a esteira do repositório no Azure Repos e abre o PR com ela.
// No Azure Repos o PR só roda a esteira por política de branch: até o ProtegerAzure, o pipeline
// roda nos pushes para dev, hml e main (gatilho trigger do YAML).
func CriarAzure(ctx context.Context, az *azure.Cliente, projeto, repo string, p Pedido) (*Criacao, error) {
	r, err := az.Repo(projeto, repo)
	if err != nil {
		return nil, err
	}
	zp, err := az.Codigo(projeto, r.ID, r.Padrao())
	if err != nil {
		return nil, fmt.Errorf("baixar código: %w", err)
	}
	dir, err := os.MkdirTemp(p.PastaTemp, "fabrica-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	arquivos, err := extrairZip(zp, dir)
	if err != nil {
		return nil, fmt.Errorf("extrair código: %w", err)
	}
	p.Repo, p.Plataforma = projeto+"/"+repo, Azure
	if len(p.Sistemas) == 0 {
		p.Sistemas = []string{"linux", "windows"}
	}
	e, err := montarPasta(ctx, p, dir, arquivos)
	if err != nil {
		return nil, err
	}
	destino := destinoDe(p.Ambientes, func(b string) bool { s, _ := az.Ponta(projeto, r.ID, b); return s != "" }, r.Padrao())
	var arqs []azure.Arquivo
	for _, a := range arquivosDa(e) {
		arqs = append(arqs, azure.Arquivo{Caminho: a[0], Conteudo: a[1]})
	}
	if err := az.Commitar(projeto, r.ID, BranchEsteira, destino, "ci: esteira com portão de QA (Esteira QA)", arqs); err != nil {
		return nil, fmt.Errorf("gravar a esteira: %w", err)
	}
	pr, err := az.AbrirPR(projeto, r.ID, BranchEsteira, destino, "Esteira com portão de QA", descricao(e, "Azure Pipelines"))
	if err != nil {
		return nil, fmt.Errorf("abrir o PR: %w", err)
	}
	return &Criacao{Esteira: e, Numero: pr.ID, Destino: destino,
		URL: fmt.Sprintf("%s/pullrequest/%d", strings.TrimSuffix(r.URL, "/"), pr.ID)}, nil
}

// ProtegerAzure (depois do merge da esteira): registra o pipeline, cria os ambientes que faltam e
// exige o pipeline verde (Build validation) em cada um. Com política ativa, só entra por PR.
func ProtegerAzure(az *azure.Cliente, projeto, repo string, ambientes []string) ([]Passo, error) {
	r, err := az.Repo(projeto, repo)
	if err != nil {
		return nil, err
	}
	id, err := az.Pipeline(projeto, r.ID, "esteira-"+r.Nome, "azure-pipelines.yml")
	if err != nil {
		return nil, fmt.Errorf("registrar o pipeline: %w", err)
	}
	passos := []Passo{{"pipeline registrado", fmt.Sprintf("esteira-%s (#%d)", r.Nome, id)}}
	for _, a := range ambientes {
		if a == "main" || a == "master" {
			a = r.Padrao()
		}
		criou, err := az.CriarBranchSeFaltar(projeto, r.ID, a, r.Padrao())
		if err != nil {
			return passos, fmt.Errorf("criar branch %s: %w", a, err)
		}
		if criou {
			passos = append(passos, Passo{"branch criada", a})
		}
		if err := az.ExigirBuild(projeto, r.ID, a, id); err != nil {
			return passos, fmt.Errorf("política de %s: %w", a, err)
		}
		passos = append(passos, Passo{"merge só por PR com a esteira verde", a})
	}
	return passos, nil
}

// extrairZip: o zip do Azure Repos, com as mesmas regras do extrair (só arquivos regulares, sem
// fuga de pasta, limite de tamanho). Uma pasta-raiz única (comum nesses zips) é descartada.
func extrairZip(dados []byte, dir string) (map[string]bool, error) {
	zr, err := zip.NewReader(bytes.NewReader(dados), int64(len(dados)))
	if err != nil {
		return nil, err
	}
	if len(zr.File) > 200000 {
		return nil, errors.New("repositório grande demais")
	}
	raiz, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = raiz.Close() }()
	prefixo := ""
	for i, f := range zr.File {
		n := strings.TrimPrefix(f.Name, "/")
		topo, _, temBarra := strings.Cut(n, "/")
		if !temBarra {
			prefixo = ""
			break
		}
		if i == 0 {
			prefixo = topo + "/"
		} else if !strings.HasPrefix(n, prefixo) {
			prefixo = ""
			break
		}
	}
	vistos := map[string]bool{}
	var total uint64
	for _, f := range zr.File {
		if !f.Mode().IsRegular() {
			continue
		}
		rel := path.Clean(strings.TrimPrefix(strings.TrimPrefix(f.Name, "/"), prefixo))
		if rel == "." || path.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, "../") || strings.Contains(rel, "node_modules/") {
			continue
		}
		total += f.UncompressedSize64
		if f.UncompressedSize64 > 64<<20 || total > 1<<30 {
			continue
		}
		if err := raiz.MkdirAll(path.Dir(rel), 0o750); err != nil {
			return nil, err
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		w, err := raiz.OpenFile(rel, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			_ = rc.Close()
			return nil, err
		}
		_, err = io.Copy(w, io.LimitReader(rc, 64<<20)) // #nosec G110 -- limitado acima
		_ = rc.Close()
		if cerr := w.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return nil, err
		}
		vistos[rel] = true
	}
	return vistos, nil
}
