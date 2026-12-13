// Package registro guarda a rodada como um livro de eventos só de acréscimo (JSON Lines),
// cada evento encadeado ao anterior por SHA-256. Editar, apagar ou reordenar uma linha
// quebra a corrente e a auditoria acusa a posição exata.
package registro

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

const Genese = "0000000000000000000000000000000000000000000000000000000000000000"

type Evento struct {
	Seq   int             `json:"seq"`
	Tipo  string          `json:"tipo"`
	Em    string          `json:"em"`
	Ant   string          `json:"ant"`
	Dados json.RawMessage `json:"dados"`
	Hash  string          `json:"hash"`
}

// Selo é o hash que o evento deveria ter, calculado sobre todos os campos menos o próprio hash.
func (e Evento) Selo() string {
	corpo := struct {
		Seq   int             `json:"seq"`
		Tipo  string          `json:"tipo"`
		Em    string          `json:"em"`
		Ant   string          `json:"ant"`
		Dados json.RawMessage `json:"dados"`
	}{e.Seq, e.Tipo, e.Em, e.Ant, e.Dados}
	b, _ := json.Marshal(corpo)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

type Livro struct {
	Caminho string
	Eventos []Evento
}

// Abrir lê o livro (vazio se ainda não existir). Não verifica: use Verificar.
func Abrir(caminho string) (*Livro, error) {
	l := &Livro{Caminho: caminho}
	return l, l.recarregar()
}

func (l *Livro) recarregar() error {
	l.Eventos = nil
	b, err := os.ReadFile(l.Caminho)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	n := 0
	for sc.Scan() {
		n++
		if len(bytes.TrimSpace(sc.Bytes())) == 0 {
			continue
		}
		var e Evento
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			return fmt.Errorf("%s linha %d: %w", l.Caminho, n, err)
		}
		l.Eventos = append(l.Eventos, e)
	}
	return sc.Err()
}

// Cabeca é o hash do último evento: publique-o no log da CI para ancorar a rodada.
func (l *Livro) Cabeca() string {
	if len(l.Eventos) == 0 {
		return Genese
	}
	return l.Eventos[len(l.Eventos)-1].Hash
}

type Quebra struct {
	Seq    int    `json:"seq"`
	Motivo string `json:"motivo"`
}

func (l *Livro) Verificar() []Quebra {
	var out []Quebra
	ant := Genese
	for i, e := range l.Eventos {
		if e.Seq != i+1 {
			out = append(out, Quebra{e.Seq, fmt.Sprintf("sequência fora de ordem na posição %d", i+1)})
		}
		if e.Ant != ant {
			out = append(out, Quebra{e.Seq, "não aponta para o evento anterior (linha removida, inserida ou reordenada)"})
		}
		if e.Selo() != e.Hash {
			out = append(out, Quebra{e.Seq, "conteúdo alterado depois de gravado"})
		}
		ant = e.Hash
	}
	return out
}

// Anexar grava um evento sob trava de arquivo, relendo o livro antes para encadear
// corretamente mesmo com vários processos (agentes em paralelo, jobs da CI).
func (l *Livro) Anexar(tipo string, dados any) (Evento, error) {
	raw, err := json.Marshal(dados)
	if err != nil {
		return Evento{}, err
	}
	if err := os.MkdirAll(filepath.Dir(l.Caminho), 0o750); err != nil {
		return Evento{}, err
	}
	liberar, err := travar(l.Caminho + ".trava")
	if err != nil {
		return Evento{}, err
	}
	defer liberar()
	if err := l.recarregar(); err != nil {
		return Evento{}, err
	}
	if q := l.Verificar(); len(q) > 0 {
		return Evento{}, fmt.Errorf("livro corrompido no evento %d (%s): nada foi gravado", q[0].Seq, q[0].Motivo)
	}
	e := Evento{Seq: len(l.Eventos) + 1, Tipo: tipo, Em: time.Now().UTC().Format(time.RFC3339Nano), Ant: l.Cabeca(), Dados: raw}
	e.Hash = e.Selo()
	linha, _ := json.Marshal(e)
	f, err := os.OpenFile(l.Caminho, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return Evento{}, err
	}
	if _, err := f.Write(append(linha, '\n')); err != nil {
		_ = f.Close()
		return Evento{}, err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return Evento{}, err
	}
	if err := f.Close(); err != nil {
		return Evento{}, err
	}
	l.Eventos = append(l.Eventos, e)
	return e, nil
}

// travar usa um arquivo criado com O_EXCL (funciona igual em Linux, macOS e Windows).
// Uma trava com mais de 2 minutos é considerada abandonada.
func travar(caminho string) (func(), error) {
	limite := time.Now().Add(15 * time.Second)
	for {
		f, err := os.OpenFile(caminho, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // #nosec G304 -- trava ao lado do livro da rodada
		if err == nil {
			fmt.Fprintf(f, "%d\n", os.Getpid())
			if err := f.Close(); err != nil {
				return nil, err
			}
			return func() { _ = os.Remove(caminho) }, nil
		}
		if !errors.Is(err, os.ErrExist) && !(runtime.GOOS == "windows" && errors.Is(err, os.ErrPermission)) {
			return nil, err
		}
		if st, e := os.Stat(caminho); e == nil && time.Since(st.ModTime()) > 2*time.Minute {
			_ = os.Remove(caminho) // outro processo pode ter removido antes: tudo bem
			continue
		}
		if time.Now().After(limite) {
			return nil, fmt.Errorf("livro travado por outro processo (%s)", caminho)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
