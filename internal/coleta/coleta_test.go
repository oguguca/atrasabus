package coleta

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/oguguca/atrasabus/internal/armazenamento"
	"github.com/oguguca/atrasabus/internal/olhovivo"
)

func TestRecentesSoTrechoContinuo(t *testing.T) {
	arq := armazenamento.NovoArquivo(t.TempDir())
	agora := time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)
	salvar := func(antes time.Duration) {
		t.Helper()
		if _, err := arq.Salvar(agora.Add(-antes), []byte(`{"hr":"16:59","l":[]}`)); err != nil {
			t.Fatal(err)
		}
	}
	// Servidor desligado entre -13 min e -8 min: o que veio antes do buraco
	// não serve (um ônibus parado lá podia ter saído e voltado).
	salvar(14 * time.Minute)
	salvar(13 * time.Minute)
	for s := 8 * 60; s >= 30; s -= 30 {
		salvar(time.Duration(s) * time.Second)
	}
	snaps, err := Recentes(arq, agora, 15*time.Minute, 2*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if len(snaps) != 16 || !snaps[0].Instante.Equal(agora.Add(-8*time.Minute)) || !snaps[15].Instante.Equal(agora.Add(-30*time.Second)) {
		t.Fatalf("leu %d coletas (%v .. %v); queria as 16 de -8 min a -30 s", len(snaps), snaps[0].Instante, snaps[len(snaps)-1].Instante)
	}

	// A mais nova é de 5 min atrás: nada serve.
	if snaps, _ := Recentes(arq, agora.Add(5*time.Minute), 15*time.Minute, 2*time.Minute); len(snaps) != 0 {
		t.Fatalf("com a última coleta velha, leu %d; queria 0", len(snaps))
	}
}

func TestHoraDeGuardar(t *testing.T) {
	// Coleta a cada 10 s (com uns ms de atraso aqui e ali), guarda a cada 30 s.
	t0 := time.Date(2026, 12, 15, 19, 0, 0, 0, time.UTC)
	var ultima time.Time
	var guardadas []int
	for i := 0; i < 12; i++ {
		agora := t0.Add(time.Duration(i)*10*time.Second + time.Duration(i%3)*7*time.Millisecond)
		if horaDeGuardar(ultima, agora, 30*time.Second, 10*time.Second) {
			ultima = agora
			guardadas = append(guardadas, i*10)
		}
	}
	if fmt.Sprint(guardadas) != "[0 30 60 90]" {
		t.Errorf("guardou nos segundos %v, queria [0 30 60 90]", guardadas)
	}
	if !horaDeGuardar(t0, t0.Add(time.Second), 0, 10*time.Second) {
		t.Error("sem GuardarACada, toda coleta deveria ser guardada")
	}
}

func TestPassageiro(t *testing.T) {
	casos := []struct {
		nome string
		err  error
		quer bool
	}{
		{"token recusado", olhovivo.ErrTokenRecusado, false},
		{"token recusado embrulhado", fmt.Errorf("relogin: %w", olhovivo.ErrTokenRecusado), false},
		{"cancelado", context.Canceled, false},
		{"503", &olhovivo.ErroStatus{Rota: "/Posicao", Status: 503}, true},
		{"429", &olhovivo.ErroStatus{Rota: "/Posicao", Status: 429}, true},
		{"404", &olhovivo.ErroStatus{Rota: "/Posicao", Status: 404}, false},
		{"erro de rede", errors.New("connection reset"), true},
	}
	for _, c := range casos {
		if got := Passageiro(c.err); got != c.quer {
			t.Errorf("%s: Passageiro = %v, queria %v", c.nome, got, c.quer)
		}
	}
}

func TestFaxinaApagaSoDiasVelhos(t *testing.T) {
	dir := t.TempDir()
	velho := time.Now().UTC().AddDate(0, 0, -31).Format("2006-01-02")
	recente := time.Now().UTC().AddDate(0, 0, -29).Format("2006-01-02")
	for _, d := range []string{velho, recente} {
		if err := os.MkdirAll(filepath.Join(dir, "raw", d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // só a limpeza inicial
	Faxina(ctx, armazenamento.NovoArquivo(dir), 30, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if _, err := os.Stat(filepath.Join(dir, "raw", velho)); !os.IsNotExist(err) {
		t.Errorf("dia de 31 dias atrás ficou")
	}
	if _, err := os.Stat(filepath.Join(dir, "raw", recente)); err != nil {
		t.Errorf("dia de 29 dias atrás sumiu: %v", err)
	}
	// 0 dias: nunca apaga.
	os.MkdirAll(filepath.Join(dir, "raw", velho), 0o755)
	Faxina(ctx, armazenamento.NovoArquivo(dir), 0, nil)
	if _, err := os.Stat(filepath.Join(dir, "raw", velho)); err != nil {
		t.Errorf("com 0 dias apagou: %v", err)
	}
}
