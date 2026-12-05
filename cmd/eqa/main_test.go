package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func rodar(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := executar(args, strings.NewReader(""), &out)
	return out.String(), err
}

func ok(t *testing.T, args ...string) string {
	t.Helper()
	out, err := rodar(t, args...)
	if err != nil {
		t.Fatalf("eqa %v: %v\n%s", args, err, out)
	}
	return out
}

func TestFluxoCompletoDaEsteira(t *testing.T) {
	dir := t.TempDir()
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	trx, _ := filepath.Abs("../../internal/importar/testdata/resultado.trx")
	os.Chdir(dir)
	for _, k := range []string{"GITHUB_ACTIONS", "GITLAB_CI", "TF_BUILD"} {
		t.Setenv(k, "")
	}

	ok(t, "iniciar", "--projeto", "loja")
	ok(t, "rodada", "nova", "--titulo", "Promoção de ambientes")
	os.WriteFile("plano.json", []byte(`{
	  "requisitos": [{"ref":"R1","texto":"PR para main só vindo de hml"}, {"ref":"R2","texto":"hotfix volta para dev","ausencia":true}],
	  "riscos": [{"ref":"K1","texto":"código não homologado em produção","impacto":"alto","probabilidade":"media","requisitos":["R1"]}],
	  "cenarios": [{"titulo":"hotfix retorna para dev","requisitos":["R2"]},
	               {"titulo":"feat direto para main é barrado","requisitos":["R1"],"riscos":["K1"],"chave":"ProibidoEntrada.Tests.PromocaoTests::Promocao_PulaAmbiente_Barra"}]
	}`), 0o644)
	if out := ok(t, "plano", "plano.json"); !strings.Contains(out, "2 requisito(s), 1 risco(s), 2 cenário(s)") {
		t.Fatal(out)
	}
	ok(t, "plano", "plano.json") // idempotente
	out := ok(t, "importar", "trx", trx, "--config", "linux-x64")
	if !strings.Contains(out, "3 execução(ões) nova(s)") || !strings.Contains(out, "1 cenário(s) criado(s)") {
		t.Fatal(out)
	}

	// falha sem triagem: barrado (código 1), não erro (código 2)
	out, err := rodar(t, "portao", "--formato", "texto")
	var b barrado
	if !errors.As(err, &b) || !strings.Contains(out, "falharam sem achado") || !strings.Contains(out, "pulado") {
		t.Fatalf("%v\n%s", err, out)
	}

	ok(t, "achado", "--tipo", "defeito", "--titulo", "hotfix não volta para dev", "--execucao", "EXE-002",
		"--severidade", "media", "--prioridade", "p2", "--just-severidade", "fluxo secundário com contorno",
		"--just-prioridade", "afeta só hotfix", "--esperado", "exige PR para dev", "--obtido", "não exige")
	// pulado (NotExecuted no TRX) é decisão explícita com motivo: não barra
	out, err = rodar(t, "portao", "--formato", "github", "--relatorio", "rel")
	if err != nil {
		t.Fatalf("deveria aprovar (defeito médio permitido): %v\n%s", err, out)
	}
	if !strings.Contains(out, "APROVADO") || !strings.Contains(out, "::warning") {
		t.Fatal(out)
	}
	for _, f := range []string{"rel/index.html", "rel/metrics.json", "rel/resumo.md"} {
		if _, err := os.Stat(f); err != nil {
			t.Fatal(err)
		}
	}
	ok(t, "auditar", "--publicado", "rel/metrics.json")

	// política mais dura no qa.ini: defeito médio barra
	ini, _ := os.ReadFile("qa.ini")
	os.WriteFile("qa.ini", bytes.Replace(ini, []byte("MaxDefeitosMedios=-1"), []byte("MaxDefeitosMedios=0"), 1), 0o644)
	out, err = rodar(t, "portao", "--formato", "azure")
	if !errors.As(err, &b) || !strings.Contains(out, "##vso[task.complete result=Failed;]") || !strings.Contains(out, "ACH-001") {
		t.Fatalf("%v\n%s", err, out)
	}

	// adulterar o registro à mão: auditoria e portão acusam
	ids := strings.Fields(ok(t, "rodada", "listar"))
	livro := filepath.Join(".qa", "rodadas", ids[0], "eventos.jsonl")
	raw, _ := os.ReadFile(livro)
	os.WriteFile(livro, bytes.Replace(raw, []byte(`"status":"falhou"`), []byte(`"status":"passou"`), 1), 0o644)
	if out, err := rodar(t, "auditar"); !errors.As(err, &b) || !strings.Contains(out, "conteúdo alterado") {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, err := rodar(t, "requisito", "--texto", "novo"); err == nil {
		t.Fatal("gravou em registro corrompido")
	}
	if _, err := rodar(t, "executar", "--cenario", "CEN-001", "--status", "passou"); err == nil {
		t.Fatal("passou sem evidência")
	}
}
