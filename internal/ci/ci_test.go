package ci

import (
	"bytes"
	"strings"
	"testing"

	"github.com/VelosoSolutionP/esteira-qa/internal/portao"
)

func TestDetectar(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	c := Detectar(env(map[string]string{"GITHUB_ACTIONS": "true", "GITHUB_EVENT_NAME": "pull_request", "GITHUB_HEAD_REF": "feat/x", "GITHUB_BASE_REF": "hml"}))
	if c.Plataforma != "github" || !c.Pedido || c.Branch != "feat/x" || c.Destino != "hml" {
		t.Fatal(c)
	}
	c = Detectar(env(map[string]string{"TF_BUILD": "True", "BUILD_REASON": "PullRequest", "SYSTEM_PULLREQUEST_TARGETBRANCH": "refs/heads/main"}))
	if c.Plataforma != "azure" || c.Destino != "main" {
		t.Fatal(c)
	}
	if Detectar(env(nil)).Plataforma != "local" {
		t.Fatal("local")
	}
}

func TestEscaparAnotacoes(t *testing.T) {
	d := portao.Decisao{Barreiras: []portao.Motivo{{Codigo: "x", Mensagem: "a\nb;c]"}}}
	var gh, az bytes.Buffer
	Emitir(&gh, "github", Contexto{}, d)
	Emitir(&az, "azure", Contexto{}, d)
	if !strings.Contains(gh.String(), "::error title=Esteira QA: x::a%0Ab;c]") {
		t.Fatal(gh.String())
	}
	if !strings.Contains(az.String(), "]a%0Ab%3Bc%5D") || !strings.Contains(az.String(), "result=Failed") {
		t.Fatal(az.String())
	}
}
