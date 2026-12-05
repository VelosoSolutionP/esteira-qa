package fabrica

import (
	"strings"
	"testing"
)

const baseZest = `# Gerado pelo ZEST Pipeline.
name: ci

on:
  push:
    branches: [main]
  pull_request:

permissions:
  contents: read

jobs:
  go:
    runs-on: ubuntu-latest
    steps:
      - run: go test ./...
  security:
    runs-on: ubuntu-latest
    steps:
      - run: trivy fs .
`

func TestCompletarMontaEsteiraValida(t *testing.T) {
	e := &Esteira{Repo: "dono/app", Pilhas: []Pilha{PilhaGo, PilhaDotnet}, JobsZest: jobsDe(baseZest)}
	p := Pedido{EqaCommit: "abc", PeCommit: "def", PeRepo: "dono/pe", Ambientes: []string{"dev", "hml", "main"}}
	ci := completar(baseZest, e, p)

	jobs := strings.Join(jobsDe(ci), ",")
	if jobs != "go,security,promocao,portao-qa,esteira-ok" {
		t.Errorf("jobs: %s", jobs)
	}
	if !strings.Contains(ci, "needs: [go, portao-qa, promocao, security]") {
		t.Errorf("esteira-ok sem os needs certos:\n%s", ci)
	}
	if !strings.Contains(ci, "on:\n  push:\n    branches: [dev, hml, main]\n  pull_request:\n    branches: [dev, hml, main]") ||
		!strings.Contains(ci, "workflow_dispatch:\n\npermissions:") || strings.Contains(ci, "branches: [main]\n") {
		t.Errorf("gatilhos dos ambientes não aplicados:\n%s", ci)
	}
	for _, s := range []string{"eqa importar gotest", "eqa importar trx", "EQA_COMMIT: abc", "ref: def"} {
		if !strings.Contains(ci, s) {
			t.Errorf("falta %q", s)
		}
	}
}

func TestDetectar(t *testing.T) {
	got := detectar(map[string]bool{"svc/go.mod": true, "src/App/App.csproj": true, "web/package.json": true})
	if len(got) != 2 || got[0] != PilhaGo || got[1] != PilhaDotnet {
		t.Fatalf("pilhas: %v", got)
	}
	if len(detectar(map[string]bool{"package.json": true})) != 0 {
		t.Fatal("node sozinho não é suportado pelo portão")
	}
}
