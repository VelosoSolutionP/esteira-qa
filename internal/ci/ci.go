// Package ci detecta a plataforma (GitHub, GitLab, Azure) e escreve a decisão do portão no formato
// que cada uma entende, igual ao "pe esteira conferir": github, gitlab, azure, texto, json.
package ci

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/VelosoSolutionP/esteira-qa/internal/nucleo"
	"github.com/VelosoSolutionP/esteira-qa/internal/portao"
)

type Contexto struct {
	Plataforma string `json:"plataforma"` // local, github, gitlab, azure
	Commit     string `json:"commit,omitempty"`
	Branch     string `json:"branch,omitempty"`
	Pedido     bool   `json:"pedido"` // PR/MR
	Destino    string `json:"destino,omitempty"`
	LinkJob    string `json:"linkJob,omitempty"`
}

func Detectar(env func(string) string) Contexto {
	switch {
	case env("GITHUB_ACTIONS") == "true":
		c := Contexto{Plataforma: "github", Commit: env("GITHUB_SHA"), Branch: env("GITHUB_REF_NAME"), Destino: env("GITHUB_BASE_REF")}
		c.Pedido = strings.HasPrefix(env("GITHUB_EVENT_NAME"), "pull_request")
		if c.Pedido && env("GITHUB_HEAD_REF") != "" {
			c.Branch = env("GITHUB_HEAD_REF")
		}
		if s, r, id := env("GITHUB_SERVER_URL"), env("GITHUB_REPOSITORY"), env("GITHUB_RUN_ID"); s != "" && r != "" && id != "" {
			c.LinkJob = s + "/" + r + "/actions/runs/" + id
		}
		return c
	case env("GITLAB_CI") == "true":
		c := Contexto{Plataforma: "gitlab", Commit: env("CI_COMMIT_SHA"), Branch: env("CI_COMMIT_REF_NAME"), LinkJob: env("CI_JOB_URL")}
		if env("CI_PIPELINE_SOURCE") == "merge_request_event" {
			c.Pedido, c.Branch, c.Destino = true, env("CI_MERGE_REQUEST_SOURCE_BRANCH_NAME"), env("CI_MERGE_REQUEST_TARGET_BRANCH_NAME")
		}
		return c
	case strings.EqualFold(env("TF_BUILD"), "true"):
		c := Contexto{Plataforma: "azure", Commit: env("BUILD_SOURCEVERSION"), Branch: env("BUILD_SOURCEBRANCHNAME")}
		if env("BUILD_REASON") == "PullRequest" {
			c.Pedido = true
			c.Branch = strings.TrimPrefix(env("SYSTEM_PULLREQUEST_SOURCEBRANCH"), "refs/heads/")
			c.Destino = strings.TrimPrefix(env("SYSTEM_PULLREQUEST_TARGETBRANCH"), "refs/heads/")
		}
		return c
	}
	return Contexto{Plataforma: "local"}
}

// Emitir escreve a decisão. formato "auto" usa o da plataforma detectada (texto se local).
func Emitir(w io.Writer, formato string, ctx Contexto, d portao.Decisao) error {
	if formato == "" || formato == "auto" {
		formato = ctx.Plataforma
		if formato == "local" {
			formato = "texto"
		}
	}
	switch formato {
	case "json":
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(struct {
			Contexto Contexto `json:"contexto"`
			portao.Decisao
		}{ctx, d})
	case "texto":
		fmt.Fprint(w, Texto(d))
	case "github":
		for _, b := range d.Barreiras {
			fmt.Fprintf(w, "::error title=Esteira QA: %s::%s\n", b.Codigo, escaparGH(linha(b)))
		}
		for _, a := range d.Avisos {
			fmt.Fprintf(w, "::warning title=Esteira QA: %s::%s\n", a.Codigo, escaparGH(linha(a)))
		}
		fmt.Fprint(w, Texto(d))
		if p := os.Getenv("GITHUB_STEP_SUMMARY"); p != "" {
			// #nosec G304 G703 -- GITHUB_STEP_SUMMARY é definido pelo runner do GitHub
			if f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
				fmt.Fprint(f, Markdown(d))
				_ = f.Close() // resumo é opcional: a decisão já saiu no log
			}
		}
	case "gitlab":
		fmt.Fprint(w, "\x1b[0Ksection_start:0:esteira_qa[collapsed=false]\r\x1b[0KEsteira QA\n")
		fmt.Fprint(w, Texto(d))
		fmt.Fprint(w, "\x1b[0Ksection_end:0:esteira_qa\r\x1b[0K\n")
	case "azure":
		for _, b := range d.Barreiras {
			fmt.Fprintf(w, "##vso[task.logissue type=error;code=%s]%s\n", b.Codigo, escaparAz(linha(b)))
		}
		for _, a := range d.Avisos {
			fmt.Fprintf(w, "##vso[task.logissue type=warning;code=%s]%s\n", a.Codigo, escaparAz(linha(a)))
		}
		fmt.Fprint(w, Texto(d))
		if !d.Aprovado {
			fmt.Fprintln(w, "##vso[task.complete result=Failed;]Esteira QA barrou")
		}
	default:
		return fmt.Errorf("formato desconhecido %q (auto, texto, json, github, gitlab, azure)", formato)
	}
	return nil
}

func linha(m portao.Motivo) string {
	if len(m.Itens) == 0 {
		return m.Mensagem
	}
	return m.Mensagem + ": " + strings.Join(m.Itens, "; ")
}

func escaparGH(s string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A").Replace(s)
}

func escaparAz(s string) string {
	return strings.NewReplacer(";", "%3B", "\r", "%0D", "\n", "%0A", "]", "%5D").Replace(s)
}

var nomeVeredito = map[string]string{
	nucleo.VereditoSemEvidencia: "Sem evidência",
	nucleo.VereditoNaoPronto:    "Não pronto",
	nucleo.VereditoRessalvas:    "Pronto com ressalvas",
	nucleo.VereditoPronto:       "Pronto",
}

func NomeVeredito(v string) string { return nomeVeredito[v] }

func pctTxt(p *float64) string {
	if p == nil {
		return "—"
	}
	return fmt.Sprintf("%.1f%%", *p)
}

func Texto(d portao.Decisao) string {
	m := d.Metricas
	var b strings.Builder
	if d.Aprovado {
		b.WriteString("✔ APROVADO pela Esteira QA\n")
	} else {
		b.WriteString("✘ BARRADO pela Esteira QA\n")
	}
	fmt.Fprintf(&b, "  rodada    %s (%s)\n", m.Rodada.ID, m.Rodada.Titulo)
	fmt.Fprintf(&b, "  veredito  %s\n", NomeVeredito(m.Veredito))
	fmt.Fprintf(&b, "  cenários  %d | passou %d, falhou %d, bloqueado %d, pulado %d, não executado %d\n",
		m.Totais.Cenarios, m.PorStatus[nucleo.Passou], m.PorStatus[nucleo.Falhou], m.PorStatus[nucleo.Bloqueado], m.PorStatus[nucleo.Pulado], m.PorStatus[nucleo.NaoExecutado])
	fmt.Fprintf(&b, "  aprovação %s | execução %s | cobertura de requisitos %s\n", pctTxt(m.TaxaAprovacao), pctTxt(m.TaxaExecucao), pctTxt(m.Cobertura))
	fmt.Fprintf(&b, "  defeitos abertos: crítica %d, alta %d, média %d, baixa %d\n",
		m.DefeitosAbertos["critica"], m.DefeitosAbertos["alta"], m.DefeitosAbertos["media"], m.DefeitosAbertos["baixa"])
	fmt.Fprintf(&b, "  cabeça do registro %s\n", m.Cabeca)
	for _, x := range d.Barreiras {
		fmt.Fprintf(&b, "\n✘ %s\n", x.Mensagem)
		for _, i := range x.Itens {
			fmt.Fprintf(&b, "    - %s\n", i)
		}
	}
	for _, x := range d.Avisos {
		fmt.Fprintf(&b, "\n! %s\n", x.Mensagem)
		for _, i := range x.Itens {
			fmt.Fprintf(&b, "    - %s\n", i)
		}
	}
	return b.String()
}

// Markdown curto para o resumo do job (GitHub) ou comentário de PR/MR.
func Markdown(d portao.Decisao) string {
	m := d.Metricas
	var b strings.Builder
	icone := "✅ Aprovado"
	if !d.Aprovado {
		icone = "❌ Barrado"
	}
	fmt.Fprintf(&b, "## Esteira QA: %s\n\n**%s** · veredito: **%s**\n\n", icone, m.Rodada.Titulo, NomeVeredito(m.Veredito))
	b.WriteString("| Cenários | Passou | Falhou | Bloqueado | Não executado | Aprovação | Cobertura |\n|---:|---:|---:|---:|---:|---:|---:|\n")
	fmt.Fprintf(&b, "| %d | %d | %d | %d | %d | %s | %s |\n\n", m.Totais.Cenarios, m.PorStatus[nucleo.Passou], m.PorStatus[nucleo.Falhou],
		m.PorStatus[nucleo.Bloqueado], m.PorStatus[nucleo.NaoExecutado], pctTxt(m.TaxaAprovacao), pctTxt(m.Cobertura))
	for _, x := range d.Barreiras {
		fmt.Fprintf(&b, "- ❌ %s\n", x.Mensagem)
		for _, i := range x.Itens {
			fmt.Fprintf(&b, "  - `%s`\n", i)
		}
	}
	for _, x := range d.Avisos {
		fmt.Fprintf(&b, "- ⚠️ %s\n", x.Mensagem)
		for _, i := range x.Itens {
			fmt.Fprintf(&b, "  - `%s`\n", i)
		}
	}
	fmt.Fprintf(&b, "\n<sub>cabeça do registro `%s`</sub>\n", m.Cabeca)
	return b.String()
}
