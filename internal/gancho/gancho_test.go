package gancho

import (
	"bytes"
	"strings"
	"testing"

	"github.com/VelosoSolutionP/esteira-qa/internal/config"
)

func decidir(t *testing.T, j string) string {
	var out bytes.Buffer
	if err := PreFerramenta(config.Padrao(), strings.NewReader(j), &out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestGanchos(t *testing.T) {
	negar := []string{
		`{"tool_name":"Write","tool_input":{"file_path":"/repo/.qa/rodadas/x/eventos.jsonl"}}`,
		`{"tool_name":"Edit","tool_input":{"file_path":"/repo/.env"}}`,
		`{"tool_name":"Read","tool_input":{"file_path":"/home/u/.ssh/id_ed25519"}}`,
		`{"tool_name":"Bash","tool_input":{"command":"sed -i s/falhou/passou/ .qa/rodadas/x/eventos.jsonl"}}`,
		`{"tool_name":"Bash","tool_input":{"command":"cat .env"}}`,
	}
	for _, j := range negar {
		if !strings.Contains(decidir(t, j), `"deny"`) {
			t.Errorf("deveria negar: %s", j)
		}
	}
	liberar := []string{
		`{"tool_name":"Read","tool_input":{"file_path":"/repo/.qa/rodadas/x/eventos.jsonl"}}`,
		`{"tool_name":"Write","tool_input":{"file_path":"/repo/.env.example"}}`,
		`{"tool_name":"Bash","tool_input":{"command":"eqa executar --cenario CEN-001 --status passou --evidencia print.png"}}`,
		`{"tool_name":"Bash","tool_input":{"command":"go test ./..."}}`,
	}
	for _, j := range liberar {
		if out := decidir(t, j); out != "" {
			t.Errorf("deveria liberar: %s → %s", j, out)
		}
	}
	if !strings.Contains(decidir(t, `{"tool_name":"Bash","tool_input":{"command":"git push --force origin main"}}`), `"ask"`) {
		t.Error("push --force deveria pedir confirmação")
	}
}
