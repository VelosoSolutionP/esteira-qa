// Package relatorio gera, numa pasta só (pronta para virar artefato da CI):
// index.html autocontido, resumo.md, metrics.json (auditável) e evidencias/ copiadas.
package relatorio

import (
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"strings"

	"github.com/VelosoSolutionP/esteira-qa/internal/ci"
	"github.com/VelosoSolutionP/esteira-qa/internal/nucleo"
	"github.com/VelosoSolutionP/esteira-qa/internal/portao"
)

//go:embed modelo.html
var arquivos embed.FS

var funcoes = template.FuncMap{
	"veredito": ci.NomeVeredito,
	"pct": func(p *float64) string {
		if p == nil {
			return "—"
		}
		return fmt.Sprintf("%.1f%%", *p)
	},
	"juntar": func(xs []string) string { return strings.Join(xs, ", ") },
	"imagem": func(e nucleo.Evidencia) bool { return strings.HasPrefix(e.Tipo, "image/") },
	"curto": func(s string) string {
		if len(s) > 12 {
			return s[:12]
		}
		return s
	},
	"st": func(s nucleo.Status) string { return string(s) },
}

type Dados struct {
	Decisao   portao.Decisao
	M         nucleo.Metricas
	E         *nucleo.Estado
	Execucoes map[string][]nucleo.Execucao
}

func Gerar(s *nucleo.Sessao, d portao.Decisao, saida string) error {
	if err := os.MkdirAll(filepath.Join(saida, "evidencias"), 0o750); err != nil {
		return err
	}
	// evidências copiadas para o relatório abrir offline, como artefato da CI
	for _, x := range s.Estado.Execucoes {
		for _, ev := range x.Evidencias {
			dst := filepath.Join(saida, filepath.FromSlash(ev.Caminho))
			if _, err := os.Stat(dst); err == nil {
				continue
			}
			b, err := os.ReadFile(filepath.Join(s.Pasta, filepath.FromSlash(ev.Caminho))) // #nosec G304 -- caminho do cofre gerado pelo próprio eqa
			if err != nil {
				continue // a auditoria já acusa
			}
			if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
				return err
			}
			// #nosec G703 -- ev.Caminho é gerado pelo cofre (evidencias/xx/<sha256>.ext)
			if err := os.WriteFile(dst, b, 0o600); err != nil {
				return err
			}
		}
	}
	mj, _ := json.MarshalIndent(d.Metricas, "", "  ")
	if err := os.WriteFile(filepath.Join(saida, "metrics.json"), mj, 0o600); err != nil {
		return err
	}
	// decisao.json: o que o painel de BI lê dos artefatos da CI (decisão + métricas, uma fonte só)
	dj, _ := json.MarshalIndent(d, "", "  ")
	if err := os.WriteFile(filepath.Join(saida, "decisao.json"), dj, 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(saida, "resumo.md"), []byte(ci.Markdown(d)), 0o600); err != nil {
		return err
	}
	dados := Dados{Decisao: d, M: d.Metricas, E: s.Estado, Execucoes: map[string][]nucleo.Execucao{}}
	for _, x := range s.Estado.Execucoes {
		dados.Execucoes[x.CenarioID] = append(dados.Execucoes[x.CenarioID], x)
	}
	t, err := template.New("modelo.html").Funcs(funcoes).ParseFS(arquivos, "modelo.html")
	if err != nil {
		return err
	}
	f, err := os.Create(filepath.Join(saida, "index.html")) // #nosec G304 -- pasta de saída informada por quem roda a CLI
	if err != nil {
		return err
	}
	defer f.Close()
	return t.Execute(f, dados)
}
