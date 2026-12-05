package nucleo

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
)

type Problema struct {
	Codigo   string `json:"codigo"`
	Mensagem string `json:"mensagem"`
}

// Auditar confere tudo que dá credibilidade ao resultado, sem confiar em quem gravou:
// corrente de eventos, hash de cada evidência, política de evidência e, se informado,
// se os números publicados (metrics.json) batem com o recálculo.
func (s *Sessao) Auditar(publicado string) []Problema {
	var out []Problema
	for _, q := range s.Livro.Verificar() {
		out = append(out, Problema{"corrente", fmt.Sprintf("evento %d: %s", q.Seq, q.Motivo)})
	}
	for _, x := range s.Estado.Execucoes {
		if (x.Status == Passou || x.Status == Falhou) && len(x.Evidencias) == 0 {
			out = append(out, Problema{"sem_evidencia", fmt.Sprintf("%s (%s) está %s sem evidência", x.ID, x.CenarioID, x.Status)})
		}
		for _, ev := range x.Evidencias {
			if err := s.Cofre.Conferir(ev); err != nil {
				out = append(out, Problema{"evidencia", fmt.Sprintf("%s: %v", x.ID, err)})
			}
		}
	}
	if publicado != "" {
		b, err := os.ReadFile(publicado) // #nosec G304 -- caminho informado por quem roda a CLI
		if err != nil {
			out = append(out, Problema{"publicado", err.Error()})
		} else {
			var pub, atual any
			calc, _ := json.Marshal(Calcular(s.Estado))
			_ = json.Unmarshal(calc, &atual) // calc acabou de ser gerado por json.Marshal
			if err := json.Unmarshal(b, &pub); err != nil {
				out = append(out, Problema{"publicado", "metrics.json inválido"})
			} else if !reflect.DeepEqual(pub, atual) {
				out = append(out, Problema{"publicado", "os números publicados não batem com o recálculo a partir do registro"})
			}
		}
	}
	return out
}
