// Package armazenamento guarda os snapshots brutos da API.
//
// Cada coleta vira um arquivo JSON comprimido em
// <dir>/raw/AAAA-MM-DD/HHMMSS.json.gz (horário UTC). Guardar o bruto permite
// reprocessar tudo depois, quando o modelo do banco mudar ou um bug for
// corrigido, sem depender de a API ainda ter aqueles dados.
package armazenamento

import (
	"compress/gzip"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Arquivo salva snapshots em disco.
type Arquivo struct {
	dir string
}

// NovoArquivo cria um armazenamento com raiz em dir.
func NovoArquivo(dir string) *Arquivo {
	return &Arquivo{dir: dir}
}

// Salvar grava dados comprimidos e devolve o caminho do arquivo.
//
// A escrita é atômica: grava num arquivo .tmp e só renomeia no fim. Se o
// processo morrer no meio, nunca fica um .json.gz pela metade.
func (a *Arquivo) Salvar(instante time.Time, dados []byte) (string, error) {
	t := instante.UTC()
	pasta := filepath.Join(a.dir, "raw", t.Format("2006-01-02"))
	if err := os.MkdirAll(pasta, 0o755); err != nil {
		return "", fmt.Errorf("criando pasta %s: %w", pasta, err)
	}

	destino := filepath.Join(pasta, t.Format("150405")+".json.gz")
	tmp := destino + ".tmp"

	if err := gravarGzip(tmp, dados); err != nil {
		os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, destino); err != nil {
		os.Remove(tmp)
		return "", fmt.Errorf("renomeando %s: %w", tmp, err)
	}
	return destino, nil
}

func gravarGzip(caminho string, dados []byte) (err error) {
	f, err := os.Create(caminho)
	if err != nil {
		return fmt.Errorf("criando %s: %w", caminho, err)
	}
	defer func() {
		if errFechar := f.Close(); err == nil && errFechar != nil {
			err = fmt.Errorf("fechando %s: %w", caminho, errFechar)
		}
	}()

	gz := gzip.NewWriter(f)
	if _, err := gz.Write(dados); err != nil {
		return fmt.Errorf("comprimindo %s: %w", caminho, err)
	}
	// Close do gzip escreve o rodapé; sem ele o arquivo fica corrompido.
	if err := gz.Close(); err != nil {
		return fmt.Errorf("finalizando gzip %s: %w", caminho, err)
	}
	return nil
}
