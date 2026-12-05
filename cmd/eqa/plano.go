package main

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"

	"github.com/VelosoSolutionP/esteira-qa/internal/nucleo"
)

// Plano: o que a IA (ou a pessoa) desenhou, aplicado de uma vez. "ref" é um apelido local ao
// arquivo (R1, K1...) que vira o ID real; IDs reais (REQ-001) também são aceitos.
type plano struct {
	Requisitos []struct {
		Ref      string `json:"ref"`
		Texto    string `json:"texto"`
		Origem   string `json:"origem"`
		Ausencia bool   `json:"ausencia"`
	} `json:"requisitos"`
	Riscos []struct {
		Ref           string   `json:"ref"`
		Texto         string   `json:"texto"`
		Impacto       any      `json:"impacto"`
		Probabilidade any      `json:"probabilidade"`
		Requisitos    []string `json:"requisitos"`
	} `json:"riscos"`
	Cenarios []struct {
		Titulo     string   `json:"titulo"`
		Tipo       string   `json:"tipo"`
		Camada     string   `json:"camada"`
		Chave      string   `json:"chave"`
		Passos     []string `json:"passos"`
		Esperado   string   `json:"esperado"`
		Requisitos []string `json:"requisitos"`
		Riscos     []string `json:"riscos"`
	} `json:"cenarios"`
}

func aplicarPlano(s *nucleo.Sessao, arq string) (map[string]int, error) {
	b, err := os.ReadFile(arq) // #nosec G304 G703 -- caminho informado por quem roda a CLI
	if err != nil {
		return nil, err
	}
	var p plano
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return nil, fmt.Errorf("%s: %w", arq, err)
	}
	refs := map[string]string{}
	mapa := func(xs []string) []string {
		out := make([]string, len(xs))
		for i, x := range xs {
			if id, ok := refs[x]; ok {
				out[i] = id
			} else {
				out[i] = x
			}
		}
		return out
	}
	n := map[string]int{"requisitos": 0, "riscos": 0, "cenarios": 0}
	for i, r := range p.Requisitos {
		res, err := s.AdicionarRequisito(nucleo.Requisito{Texto: r.Texto, Origem: r.Origem, Ausencia: r.Ausencia})
		if err != nil {
			return n, fmt.Errorf("requisitos[%d]: %w", i, err)
		}
		if r.Ref != "" {
			refs[r.Ref] = res.ID
		}
		if res.Criado {
			n["requisitos"]++
		}
	}
	for i, r := range p.Riscos {
		res, err := s.AdicionarRisco(nucleo.Risco{Texto: r.Texto, Impacto: nivel(fmt.Sprint(r.Impacto)),
			Probabilidade: nivel(fmt.Sprint(r.Probabilidade)), RequisitoIDs: mapa(r.Requisitos)})
		if err != nil {
			return n, fmt.Errorf("riscos[%d]: %w", i, err)
		}
		if r.Ref != "" {
			refs[r.Ref] = res.ID
		}
		if res.Criado {
			n["riscos"]++
		}
	}
	for i, c := range p.Cenarios {
		res, err := s.AdicionarCenario(nucleo.Cenario{Titulo: c.Titulo, Tipo: c.Tipo, Camada: c.Camada, Chave: c.Chave,
			Passos: c.Passos, Esperado: c.Esperado, RequisitoIDs: mapa(c.Requisitos), RiscoIDs: mapa(c.Riscos), Automatizado: c.Chave != ""})
		if err != nil {
			return n, fmt.Errorf("cenarios[%d]: %w", i, err)
		}
		if res.Criado {
			n["cenarios"]++
		}
	}
	return n, nil
}

// exportarJUnit escreve o status consolidado de cada cenário como JUnit, para o painel de
// testes do GitLab (artifacts:reports:junit) e do Azure (PublishTestResults).
func exportarJUnit(s *nucleo.Sessao, arq string) error {
	m := nucleo.Calcular(s.Estado)
	type msg struct {
		Mensagem string `xml:"message,attr"`
	}
	type caso struct {
		Nome   string `xml:"name,attr"`
		Classe string `xml:"classname,attr"`
		Falha  *msg   `xml:"failure"`
		Pulado *msg   `xml:"skipped"`
	}
	type suite struct {
		XMLName xml.Name `xml:"testsuite"`
		Nome    string   `xml:"name,attr"`
		Testes  int      `xml:"tests,attr"`
		Falhas  int      `xml:"failures,attr"`
		Pulados int      `xml:"skipped,attr"`
		Casos   []caso   `xml:"testcase"`
	}
	su := suite{Nome: "Esteira QA · " + m.Rodada.Titulo}
	for _, c := range m.Cenarios {
		k := caso{Nome: c.ID + " " + c.Titulo, Classe: "esteira-qa." + nz(c.Camada, "cenario")}
		switch c.Status {
		case nucleo.Falhou:
			k.Falha = &msg{"falhou; achados: " + fmt.Sprint(c.Achados)}
			su.Falhas++
		case nucleo.Bloqueado:
			k.Falha = &msg{"bloqueado"}
			su.Falhas++
		case nucleo.Pulado, nucleo.NaoExecutado:
			k.Pulado = &msg{string(c.Status)}
			su.Pulados++
		}
		su.Casos = append(su.Casos, k)
	}
	su.Testes = len(su.Casos)
	b, err := xml.MarshalIndent(su, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(arq, append([]byte(xml.Header), b...), 0o600) // #nosec G703 -- caminho informado por quem roda a CLI
}

func nz(s, d string) string {
	if s == "" {
		return d
	}
	return s
}
