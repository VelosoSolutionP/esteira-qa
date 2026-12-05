// Package ini lê arquivos no costume do PE.ini (ACBr): [Secao] e Chave=Valor.
// Seções e chaves não diferenciam maiúsculas; comentários com ';' ou '#' no início
// da linha ou depois de um espaço.
package ini

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
)

type Arquivo struct {
	ordem  []string
	secoes map[string]*Secao
}

type Secao struct {
	Nome   string
	ordem  []string
	chaves map[string]string
}

func Ler(caminho string) (*Arquivo, error) {
	f, err := os.Open(caminho) // #nosec G304 -- caminho informado por quem roda a CLI
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return Analisar(f)
}

func Analisar(r io.Reader) (*Arquivo, error) {
	a := &Arquivo{secoes: map[string]*Secao{}}
	atual := a.secao("")
	sc := bufio.NewScanner(r)
	n := 0
	for sc.Scan() {
		n++
		linha := strings.TrimSpace(tirarComentario(sc.Text()))
		if linha == "" {
			continue
		}
		if strings.HasPrefix(linha, "[") {
			if !strings.HasSuffix(linha, "]") {
				return nil, fmt.Errorf("linha %d: seção sem ']'", n)
			}
			atual = a.secao(strings.TrimSpace(linha[1 : len(linha)-1]))
			continue
		}
		k, v, ok := strings.Cut(linha, "=")
		if !ok {
			return nil, fmt.Errorf("linha %d: esperado Chave=Valor", n)
		}
		atual.Definir(strings.TrimSpace(k), strings.TrimSpace(v))
	}
	return a, sc.Err()
}

func tirarComentario(s string) string {
	t := strings.TrimSpace(s)
	if strings.HasPrefix(t, ";") || strings.HasPrefix(t, "#") {
		return ""
	}
	for i := 1; i < len(s); i++ {
		if (s[i] == ';' || s[i] == '#') && (s[i-1] == ' ' || s[i-1] == '\t') {
			return s[:i]
		}
	}
	return s
}

func (a *Arquivo) secao(nome string) *Secao {
	k := strings.ToLower(nome)
	if s, ok := a.secoes[k]; ok {
		return s
	}
	s := &Secao{Nome: nome, chaves: map[string]string{}}
	a.secoes[k] = s
	a.ordem = append(a.ordem, k)
	return s
}

// Secao devolve a seção (vazia se não existir, nunca nil).
func (a *Arquivo) Secao(nome string) *Secao {
	if s, ok := a.secoes[strings.ToLower(nome)]; ok {
		return s
	}
	return &Secao{Nome: nome, chaves: map[string]string{}}
}

// ComPrefixo devolve as seções cujo nome começa com prefixo (ex.: "Ambiente."), na ordem do arquivo.
func (a *Arquivo) ComPrefixo(prefixo string) []*Secao {
	var out []*Secao
	p := strings.ToLower(prefixo)
	for _, k := range a.ordem {
		if strings.HasPrefix(k, p) {
			out = append(out, a.secoes[k])
		}
	}
	return out
}

func (s *Secao) Definir(chave, valor string) {
	k := strings.ToLower(chave)
	if _, ok := s.chaves[k]; !ok {
		s.ordem = append(s.ordem, k)
	}
	s.chaves[k] = valor
}

func (s *Secao) Texto(chave, padrao string) string {
	if v, ok := s.chaves[strings.ToLower(chave)]; ok && v != "" {
		return v
	}
	return padrao
}

func (s *Secao) Bool(chave string, padrao bool) bool {
	switch strings.ToLower(s.Texto(chave, "")) {
	case "sim", "s", "true", "1", "yes":
		return true
	case "nao", "não", "n", "false", "0", "no":
		return false
	}
	return padrao
}

func (s *Secao) Int(chave string, padrao int) int {
	var n int
	if _, err := fmt.Sscan(s.Texto(chave, ""), &n); err != nil {
		return padrao
	}
	return n
}

func (s *Secao) Lista(chave string) []string {
	var out []string
	for _, p := range strings.Split(s.Texto(chave, ""), ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
