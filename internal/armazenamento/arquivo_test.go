package armazenamento

import (
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSalvarGravaGzipNoCaminhoCerto(t *testing.T) {
	dir := t.TempDir()
	a := NovoArquivo(dir)

	// 23:30 em SP (UTC-3) já é o dia seguinte em UTC: o caminho usa UTC.
	sp := time.FixedZone("SP", -3*60*60)
	instante := time.Date(2026, 12, 11, 23, 30, 15, 0, sp)
	dados := []byte(`{"hr":"23:30","l":[]}`)

	caminho, err := a.Salvar(instante, dados)
	if err != nil {
		t.Fatalf("Salvar: %v", err)
	}

	esperado := filepath.Join(dir, "raw", "2026-12-12", "023015.json.gz")
	if caminho != esperado {
		t.Errorf("caminho = %s, esperava %s", caminho, esperado)
	}

	f, err := os.Open(caminho)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("arquivo não é gzip válido: %v", err)
	}
	lido, err := io.ReadAll(gz)
	if err != nil {
		t.Fatal(err)
	}
	if string(lido) != string(dados) {
		t.Errorf("conteúdo = %s, esperava %s", lido, dados)
	}

	if _, err := os.Stat(caminho + ".tmp"); !os.IsNotExist(err) {
		t.Errorf("arquivo .tmp deveria ter sido removido")
	}
}
