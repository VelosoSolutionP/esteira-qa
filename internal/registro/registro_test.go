package registro

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestCorrenteDetectaAlteracao(t *testing.T) {
	p := filepath.Join(t.TempDir(), "eventos.jsonl")
	l, _ := Abrir(p)
	for i := 0; i < 3; i++ {
		if _, err := l.Anexar("x", map[string]int{"n": i}); err != nil {
			t.Fatal(err)
		}
	}
	if q := l.Verificar(); len(q) != 0 {
		t.Fatalf("livro íntegro acusou quebra: %v", q)
	}
	b, _ := os.ReadFile(p)
	os.WriteFile(p, []byte(strings.Replace(string(b), `{"n":1}`, `{"n":9}`, 1)), 0o644)
	l2, _ := Abrir(p)
	q := l2.Verificar()
	if len(q) != 1 || q[0].Seq != 2 {
		t.Fatalf("esperava quebra no evento 2, veio %v", q)
	}
	if _, err := l2.Anexar("y", 1); err == nil {
		t.Fatal("não deveria anexar em livro corrompido")
	}
}

func TestCorrenteDetectaRemocao(t *testing.T) {
	p := filepath.Join(t.TempDir(), "eventos.jsonl")
	l, _ := Abrir(p)
	for i := 0; i < 3; i++ {
		l.Anexar("x", i)
	}
	linhas := strings.SplitAfter(string(must(os.ReadFile(p))), "\n")
	os.WriteFile(p, []byte(linhas[0]+linhas[2]), 0o644)
	l2, _ := Abrir(p)
	if len(l2.Verificar()) == 0 {
		t.Fatal("remoção de linha não foi detectada")
	}
}

func TestAnexarConcorrente(t *testing.T) {
	p := filepath.Join(t.TempDir(), "eventos.jsonl")
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			l, _ := Abrir(p)
			if _, err := l.Anexar("x", i); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	l, _ := Abrir(p)
	if len(l.Eventos) != 20 || len(l.Verificar()) != 0 {
		t.Fatalf("eventos=%d quebras=%v", len(l.Eventos), l.Verificar())
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
