package coleta

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/oguguca/atrasabus/internal/olhovivo"
)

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
