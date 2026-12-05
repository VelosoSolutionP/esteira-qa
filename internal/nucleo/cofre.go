package nucleo

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"
)

// Cofre guarda evidências endereçadas por conteúdo: evidencias/ab/abcdef...ext.
// O mesmo arquivo importado duas vezes ocupa espaço uma vez só.
type Cofre struct{ Raiz string } // Raiz = pasta de estado (.qa)

func (c Cofre) Guardar(origem string) (Evidencia, error) {
	f, err := os.Open(origem) // #nosec G304 -- arquivo de evidência informado por quem roda a CLI
	if err != nil {
		return Evidencia{}, fmt.Errorf("evidência %s: %w", origem, err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		return Evidencia{}, fmt.Errorf("evidência %s não é um arquivo", origem)
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return Evidencia{}, err
	}
	return c.GuardarBytes(filepath.Base(origem), b)
}

func (c Cofre) GuardarBytes(nome string, b []byte) (Evidencia, error) {
	if len(b) == 0 {
		return Evidencia{}, fmt.Errorf("evidência %s está vazia", nome)
	}
	h := sha256.Sum256(b)
	hx := hex.EncodeToString(h[:])
	ext := strings.ToLower(filepath.Ext(nome))
	rel := filepath.ToSlash(filepath.Join("evidencias", hx[:2], hx+ext))
	dst := filepath.Join(c.Raiz, rel)
	if _, err := os.Stat(dst); err != nil {
		if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
			return Evidencia{}, err
		}
		tmp := dst + ".tmp"
		if err := os.WriteFile(tmp, b, 0o400); err != nil {
			return Evidencia{}, err
		}
		if err := os.Rename(tmp, dst); err != nil {
			return Evidencia{}, err
		}
	}
	return Evidencia{Nome: nome, SHA256: hx, Bytes: int64(len(b)), Tipo: mime.TypeByExtension(ext), Caminho: rel}, nil
}

// Conferir recalcula o hash do arquivo guardado.
func (c Cofre) Conferir(e Evidencia) error {
	b, err := os.ReadFile(filepath.Join(c.Raiz, filepath.FromSlash(e.Caminho)))
	if err != nil {
		return fmt.Errorf("evidência %s sumiu", e.Caminho)
	}
	h := sha256.Sum256(b)
	if hex.EncodeToString(h[:]) != e.SHA256 {
		return fmt.Errorf("evidência %s foi alterada (hash não confere)", e.Caminho)
	}
	return nil
}
