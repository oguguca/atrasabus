package coleta

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/oguguca/atrasabus/internal/olhovivo"
)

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
