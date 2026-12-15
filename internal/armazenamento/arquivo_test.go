package armazenamento

import (
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLerEntre(t *testing.T) {
	dir := t.TempDir()
	a := NovoArquivo(dir)
	// Passa da meia-noite UTC: os arquivos ficam em duas pastas.
	t0 := time.Date(2026, 12, 15, 23, 58, 0, 0, time.UTC)
	for _, s := range []int{0, 30, 60, 90, 120, 150} {
		if _, err := a.Salvar(t0.Add(time.Duration(s)*time.Second), []byte(fmt.Sprintf(`{"s":%d}`, s))); err != nil {
			t.Fatal(err)
		}
	}
	// Um .tmp largado por um processo morto não conta.
	os.WriteFile(filepath.Join(dir, "raw", "2026-12-16", "000045.json.gz.tmp"), []byte("lixo"), 0o644)

	lidos, err := a.LerEntre(t0.Add(45*time.Second), t0.Add(120*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	var segundos []int
	for _, l := range lidos {
		segundos = append(segundos, int(l.Instante.Sub(t0).Seconds()))
	}
	if fmt.Sprint(segundos) != "[60 90 120]" {
		t.Fatalf("leu os segundos %v, queria [60 90 120] em ordem", segundos)
	}
	if string(lidos[0].Dados) != `{"s":60}` {
		t.Errorf("conteúdo %s", lidos[0].Dados)
	}
}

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
