package bi

import "testing"

func TestLerVulns(t *testing.T) {
	log := "2026-12-06T04:35:00Z Total: 23 (HIGH: 22, CRITICAL: 1)\n2026-12-06T04:35:00Z Total: 35 (HIGH: 34, CRITICAL: 1)\n"
	fs := LerVulns("Segurança do repositório", "u", log)
	if len(fs) != 1 || fs[0].Altas != 56 || fs[0].Criticas != 2 {
		t.Fatalf("trivy: %+v", fs)
	}
	npm := "2026-12-06T04:35:00Z 4 vulnerabilities (1 moderate, 2 high, 1 critical)\n2026-12-06T04:35:00Z 3 high severity vulnerabilities\n"
	fs = LerVulns("Node api", "u", npm)
	if len(fs) != 1 || fs[0].Altas != 3 || fs[0].Criticas != 1 {
		t.Fatalf("npm: %+v", fs)
	}
	if fs := LerVulns("Go .", "u", "Summary:\n  Files  : 30\n  Issues : 4\n"); len(fs) != 1 || fs[0].Altas != 4 {
		t.Fatalf("gosec: %+v", fs)
	}
}

func TestPontuar(t *testing.T) {
	ok := 100.0
	s := Saude{Workflow: true, TaxaVerde: &ok, Etapas: []Etapa{{Categoria: "build", Resultado: "success"}}}
	pontuar(&s, &Rodada{Aprovado: true, Cenarios: 10, TaxaAprovacao: &ok})
	if s.Indice != 100 || s.Risco != "baixo" {
		t.Fatalf("limpo: %+v", s)
	}
	r := Saude{Workflow: true, Seguranca: Seguranca{Criticas: 1, Altas: 30}, Deploy: &DeployInfo{Estado: "failure", Bloqueado: true}}
	pontuar(&r, &Rodada{Aprovado: false, Cenarios: 10})
	if r.Indice >= 50 || r.Risco != "critico" || len(r.Penalidade) < 3 {
		t.Fatalf("arriscado: %+v", r)
	}
}
