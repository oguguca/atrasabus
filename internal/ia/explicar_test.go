package ia

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/oguguca/atrasabus/internal/rota"
)

type geradorFalso struct {
	resposta string
	pedido   string
}

func (g *geradorFalso) Gerar(_ context.Context, _, pedido string) (string, error) {
	g.pedido = pedido
	return g.resposta, nil
}

func opcaoTeste() rota.Opcao {
	sp := time.FixedZone("SP", -3*3600)
	h := func(hh, mm int) time.Time { return time.Date(2026, 12, 16, hh, mm, 0, 0, sp) }
	return rota.Opcao{
		Saida: h(6, 45), Chegada: h(7, 10), Minutos: 25, Conducoes: 2, CaminhadaM: 100,
		Trechos: []rota.Trecho{
			{Modo: "onibus", De: rota.Local{Nome: "Parada A", Lat: -23.55, Lon: -46.64}, Para: rota.Local{Nome: "Parada C"},
				Saida: h(6, 50), Chegada: h(7, 0), Paradas: 2,
				Linha: &rota.InfoLinha{Codigo: "8000-10", Nome: "Term. A - Term. C", Destino: "Term. C"}},
			{Modo: "a_pe", De: rota.Local{Nome: "Parada C"}, Para: rota.Local{Nome: "Estação Um"}, Saida: h(7, 0), Chegada: h(7, 2), Metros: 100},
			{Modo: "metro", De: rota.Local{Nome: "Estação Um"}, Para: rota.Local{Nome: "Destino"},
				Saida: h(7, 5), Chegada: h(7, 10), Paradas: 2,
				Linha: &rota.InfoLinha{Codigo: "L1", Nome: "Linha 1-Azul", Destino: "Estação Três"}},
		},
	}
}

func TestExplicarMandaSoARotaSemCoordenadas(t *testing.T) {
	g := &geradorFalso{resposta: "1. Pegue o 8000-10.\n2. Ande 100 m.\n3. Pegue a Linha 1-Azul."}
	texto, err := Explicar(context.Background(), g, "Parque Ibirapuera", opcaoTeste())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(texto, "1. Pegue o 8000-10.") {
		t.Errorf("texto: %q", texto)
	}
	for _, deve := range []string{"8000-10", "Parada A", "06:50", "Parque Ibirapuera", "Linha 1-Azul"} {
		if !strings.Contains(g.pedido, deve) {
			t.Errorf("pedido sem %q", deve)
		}
	}
	// A posição da pessoa não vai para a empresa da IA.
	if strings.Contains(g.pedido, "-23.55") || strings.Contains(g.pedido, "-46.64") {
		t.Errorf("pedido não pode levar coordenadas:\n%s", g.pedido)
	}
}

func TestExplicarRecusaLinhaInventada(t *testing.T) {
	g := &geradorFalso{resposta: "1. Pegue o 8000-10 ou, se preferir, o 6450-10."}
	_, err := Explicar(context.Background(), g, "Parque Ibirapuera", opcaoTeste())
	if !errors.Is(err, ErrInventou) || !strings.Contains(err.Error(), "6450-10") {
		t.Errorf("queria ErrInventou citando 6450-10, veio %v", err)
	}
}
