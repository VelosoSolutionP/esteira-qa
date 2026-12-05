package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestModeloEAutorizacao(t *testing.T) {
	p := filepath.Join(t.TempDir(), "qa.ini")
	os.WriteFile(p, []byte(strings.ReplaceAll(Modelo, "{{projeto}}", "loja")+"\n[Seguranca]\nHostsBloqueados=loja.com.br\n"), 0o644)
	c, err := Carregar(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.Projeto != "loja" || len(c.Ambientes) != 2 || c.Portao.MaxDefeitosMedios != -1 || c.Portao.FalhaSemTriagem != "barrar" {
		t.Fatalf("%+v", c)
	}
	if a, err := c.AutorizarURL("http://127.0.0.1:3000/x"); err != nil || a.Nome != "local" {
		t.Fatal(a, err)
	}
	if a, err := c.AutorizarURL("https://hml.exemplo.test/api"); err != nil || a.PermiteEscrita {
		t.Fatal(a, err)
	}
	for _, u := range []string{"https://api.loja.com.br", "https://outro.test", "nada"} {
		if _, err := c.AutorizarURL(u); err == nil {
			t.Errorf("%s autorizado", u)
		}
	}
	if !c.Protegido("/app/.env") || c.Protegido("/app/.env.example") || !c.Protegido("k/server.pem") {
		t.Fatal("arquivos protegidos")
	}
}

func TestSemArquivoUsaPadrao(t *testing.T) {
	c, err := Carregar(filepath.Join(t.TempDir(), "nao-existe.ini"))
	if err != nil || c.PastaEstado != ".qa" {
		t.Fatal(c, err)
	}
}
