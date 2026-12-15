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
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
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

// ApagarAntesDe apaga as pastas de dia (raw/AAAA-MM-DD) anteriores ao dia
// de limite (UTC) e devolve os dias apagados, em ordem. Só mexe em pastas
// com nome de data dentro de raw: qualquer outra coisa fica.
func (a *Arquivo) ApagarAntesDe(limite time.Time) ([]string, error) {
	raw := filepath.Join(a.dir, "raw")
	entradas, err := os.ReadDir(raw)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	corte := limite.UTC().Format("2006-01-02")
	var apagados []string
	for _, e := range entradas { // ReadDir já vem em ordem de nome = de data
		if !e.IsDir() {
			continue
		}
		if _, err := time.Parse("2006-01-02", e.Name()); err != nil || e.Name() >= corte {
			continue
		}
		if err := os.RemoveAll(filepath.Join(raw, e.Name())); err != nil {
			return apagados, fmt.Errorf("apagando %s: %w", e.Name(), err)
		}
		apagados = append(apagados, e.Name())
	}
	return apagados, nil
}

// Gravado é um snapshot lido do disco.
type Gravado struct {
	Instante time.Time
	Dados    []byte
}

// LerEntre devolve, em ordem de horário, os snapshots gravados de desde até
// ate (inclusive).
func (a *Arquivo) LerEntre(desde, ate time.Time) ([]Gravado, error) {
	desde, ate = desde.UTC(), ate.UTC()
	var lidos []Gravado
	for dia := desde.Truncate(24 * time.Hour); !dia.After(ate); dia = dia.Add(24 * time.Hour) {
		pasta := filepath.Join(a.dir, "raw", dia.Format("2006-01-02"))
		nomes, err := filepath.Glob(filepath.Join(pasta, "*.json.gz"))
		if err != nil {
			return nil, err
		}
		for _, caminho := range nomes {
			hhmmss := strings.TrimSuffix(filepath.Base(caminho), ".json.gz")
			instante, err := time.Parse("2006-01-02150405", dia.Format("2006-01-02")+hhmmss)
			if err != nil || instante.Before(desde) || instante.After(ate) {
				continue
			}
			dados, err := lerGzip(caminho)
			if err != nil {
				return nil, err
			}
			lidos = append(lidos, Gravado{Instante: instante, Dados: dados})
		}
	}
	sort.Slice(lidos, func(i, j int) bool { return lidos[i].Instante.Before(lidos[j].Instante) })
	return lidos, nil
}

func lerGzip(caminho string) ([]byte, error) {
	f, err := os.Open(caminho)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, fmt.Errorf("lendo %s: %w", caminho, err)
	}
	dados, err := io.ReadAll(gz)
	if err != nil {
		return nil, fmt.Errorf("lendo %s: %w", caminho, err)
	}
	return dados, nil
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
