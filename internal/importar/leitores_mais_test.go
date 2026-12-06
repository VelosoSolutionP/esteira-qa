package importar

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/VelosoSolutionP/esteira-qa/internal/nucleo"
)

func conferir(t *testing.T, casos []Caso, err error, quer map[string]nucleo.Status) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]nucleo.Status{}
	for _, c := range casos {
		got[c.Classe+"::"+c.Nome] = c.Status
	}
	for k, v := range quer {
		if got[k] != v {
			t.Errorf("%s: quer %s, veio %q (todos: %v)", k, v, got[k], got)
		}
	}
	if len(got) != len(quer) {
		t.Errorf("quer %d casos, veio %d: %v", len(quer), len(got), got)
	}
}

func TestJestEVitestLinuxEWindowsNoMesmoCenario(t *testing.T) {
	lin := `{"testResults":[{"name":"/home/runner/work/app/app/web/soma.test.ts","assertionResults":[
	  {"ancestorTitles":["soma"],"title":"dois números","status":"passed","duration":3,"failureMessages":[]},
	  {"ancestorTitles":["soma"],"title":"negativo","status":"failed","duration":1,"failureMessages":["\u001b[31mExpected 1\u001b[39m"]},
	  {"ancestorTitles":[],"title":"depois","status":"todo","failureMessages":[]}]}]}`
	win := `{"testResults":[{"name":"D:\\a\\app\\app\\web\\soma.test.ts","assertionResults":[
	  {"ancestorTitles":["soma"],"title":"dois números","status":"passed","duration":3,"failureMessages":[]}]}]}`
	c, err := LerJest([]byte(lin), "")
	conferir(t, c, err, map[string]nucleo.Status{
		"web/soma.test.ts::soma › dois números": nucleo.Passou,
		"web/soma.test.ts::soma › negativo":     nucleo.Falhou,
		"web/soma.test.ts::depois":              nucleo.Pulado,
	})
	if c[1].Mensagem != "Expected 1" {
		t.Errorf("mensagem sem ANSI: %q", c[1].Mensagem)
	}
	w, err := LerJest([]byte(win), "")
	conferir(t, w, err, map[string]nucleo.Status{"web/soma.test.ts::soma › dois números": nucleo.Passou})
}

func TestRSpec(t *testing.T) {
	j := `{"examples":[
	  {"full_description":"Pedido calcula total","status":"passed","file_path":"./spec/pedido_spec.rb","run_time":0.01},
	  {"full_description":"Pedido aplica cupom","status":"failed","file_path":"./spec/pedido_spec.rb","run_time":0.02,
	   "exception":{"class":"RSpec::Expectations::ExpectationNotMetError","message":"expected 90 got 100","backtrace":["spec/pedido_spec.rb:9"]}},
	  {"full_description":"Pedido frete","status":"pending","file_path":"./spec/pedido_spec.rb","pending_message":"sem API"}]}`
	c, err := LerRSpec([]byte(j), "")
	conferir(t, c, err, map[string]nucleo.Status{
		"spec/pedido_spec.rb::Pedido calcula total": nucleo.Passou,
		"spec/pedido_spec.rb::Pedido aplica cupom":  nucleo.Falhou,
		"spec/pedido_spec.rb::Pedido frete":         nucleo.Pulado,
	})
}

func TestDartEFlutter(t *testing.T) {
	j := `Running "flutter pub get"...
{"protocolVersion":"0.1.1","type":"start","time":0}
{"suite":{"id":0,"platform":"vm","path":"/home/runner/work/app/app/test/soma_test.dart"},"type":"suite","time":1}
{"test":{"id":1,"name":"loading test/soma_test.dart","suiteID":0},"type":"testStart","time":2}
{"testID":1,"result":"success","skipped":false,"hidden":true,"type":"testDone","time":50}
{"test":{"id":3,"name":"soma dois","suiteID":0},"type":"testStart","time":60}
{"testID":3,"result":"success","skipped":false,"hidden":false,"type":"testDone","time":70}
{"test":{"id":4,"name":"soma falha","suiteID":0},"type":"testStart","time":71}
{"testID":4,"error":"Expected: 3 Actual: 4","stackTrace":"test/soma_test.dart 9","isFailure":true,"type":"error","time":75}
{"testID":4,"result":"failure","skipped":false,"hidden":false,"type":"testDone","time":76}
{"test":{"id":5,"name":"depois","suiteID":0},"type":"testStart","time":77}
{"testID":5,"result":"success","skipped":true,"hidden":false,"type":"testDone","time":78}
{"success":false,"type":"done","time":80}`
	c, err := LerDart([]byte(j), "")
	conferir(t, c, err, map[string]nucleo.Status{
		"test/soma_test.dart::soma dois":  nucleo.Passou,
		"test/soma_test.dart::soma falha": nucleo.Falhou,
		"test/soma_test.dart::depois":     nucleo.Pulado,
	})
}

func TestCargo(t *testing.T) {
	txt := "   Compiling app v0.1.0\r\n     Running unittests src/lib.rs (target/debug/deps/app-1a2b)\r\n\r\nrunning 3 tests\r\n" +
		"test calc::soma ... ok\r\ntest calc::divide ... FAILED\r\ntest calc::lento ... ignored, demora\r\n\r\nfailures:\r\n\r\n" +
		"---- calc::divide stdout ----\r\nthread 'calc::divide' panicked at src/lib.rs:9:\r\ndivisão por zero\r\n\r\nfailures:\r\n    calc::divide\r\n\r\n" +
		"test result: FAILED. 1 passed; 1 failed; 1 ignored\r\n     Running tests/api.rs (target/debug/deps/api-9f)\r\ntest pedidos ... ok\r\n"
	c, err := LerCargo([]byte(txt), "")
	conferir(t, c, err, map[string]nucleo.Status{
		"src/lib.rs::calc::soma":   nucleo.Passou,
		"src/lib.rs::calc::divide": nucleo.Falhou,
		"src/lib.rs::calc::lento":  nucleo.Pulado,
		"tests/api.rs::pedidos":    nucleo.Passou,
	})
	for _, k := range c {
		if k.Nome == "calc::divide" && k.Mensagem == "" {
			t.Error("falha sem a saída do panic")
		}
	}
}

func TestComando(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "cmd-web.log"), []byte("FAIL src/app.spec.ts\n1 failed"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := LerComando([]byte(`{"nome":"npm test (web)","codigo":1,"log":"cmd-web.log"}`), dir)
	conferir(t, c, err, map[string]nucleo.Status{"comando::npm test (web)": nucleo.Falhou})
	if len(c[0].Anexos) != 1 || c[0].Mensagem == "" {
		t.Errorf("log não virou evidência: %+v", c[0])
	}
	if _, err := LerComando([]byte(`{"nome":"x"}`), dir); err == nil {
		t.Error("sem código deveria falhar")
	}
}

func TestNomeEscapadoDuasVezes(t *testing.T) {
	if got := desescapar(`dev diz &quot;libera&quot; &amp; segue`); got != `dev diz "libera" & segue` {
		t.Fatal(got)
	}
}
