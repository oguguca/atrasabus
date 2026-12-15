package api

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/oguguca/atrasabus/internal/olhovivo"
)

// frota monta uma coleta com os ônibus da linha 8319-10 nas posições dadas.
func frota(t0 time.Time, pos map[string][2]float64) *olhovivo.Posicoes {
	l := olhovivo.Linha{Letreiro: "8319-10", Codigo: 34807, Sentido: 2, TerminalSecundario: "SESC POMPÉIA"}
	for p, c := range pos {
		l.Veiculos = append(l.Veiculos, olhovivo.Veiculo{Prefixo: olhovivo.Prefixo(p), Horario: t0, Lat: c[0], Lon: c[1]})
	}
	return &olhovivo.Posicoes{Hora: "12:00", Linhas: []olhovivo.Linha{l}}
}

func TestComboioSoComOnibusAndando(t *testing.T) {
	s := novoServidor(t)
	t0 := time.Date(2026, 12, 15, 15, 0, 0, 0, time.UTC)

	// 1ª coleta: A e B a ~110 m; C parado no terminal, colado em D.
	s.Atualizar(frota(t0, map[string][2]float64{
		"A": {-23.5500, -46.7000}, "B": {-23.5510, -46.7000},
		"C": {-23.6000, -46.7500}, "D": {-23.6001, -46.7500},
	}), t0)
	if n := len(s.atual.Load().comboios); n != 0 {
		t.Fatalf("na 1ª coleta ninguém foi visto andando ainda; achou %d comboios", n)
	}

	// 2ª coleta, 150 s depois: A e B andaram ~450 m juntos; C e D, no
	// terminal, trocaram de baia (~170 m).
	t1 := t0.Add(150 * time.Second)
	s.Atualizar(frota(t1, map[string][2]float64{
		"A": {-23.5540, -46.7000}, "B": {-23.5550, -46.7000},
		"C": {-23.6015, -46.7500}, "D": {-23.6016, -46.7500},
	}), t1)
	cs := s.atual.Load().comboios
	if len(cs) != 1 {
		t.Fatalf("queria 1 comboio (A e B), achou %+v", cs)
	}
	c := cs[0]
	if len(c.Prefixos) != 2 || c.Prefixos[0] != "A" || c.Prefixos[1] != "B" || c.Destino != "SESC POMPÉIA" {
		t.Errorf("comboio inesperado: %+v", c)
	}
	if c.Distancia < 100 || c.Distancia > 120 {
		t.Errorf("distância %d m, queria ~111", c.Distancia)
	}
}

func TestEncontroDeUmaVezSoNaoEComboio(t *testing.T) {
	s := novoServidor(t)
	t0 := time.Date(2026, 12, 15, 15, 0, 0, 0, time.UTC)
	// A e B começam a 1,1 km e andam; na 2ª coleta aparecem no mesmo ponto
	// (encaixe da SPTrans). Antes estavam longe: não conta.
	s.Atualizar(frota(t0, map[string][2]float64{"A": {-23.5500, -46.7000}, "B": {-23.5600, -46.7000}}), t0)
	t1 := t0.Add(150 * time.Second)
	s.Atualizar(frota(t1, map[string][2]float64{"A": {-23.5550, -46.7000}, "B": {-23.5550, -46.7000}}), t1)
	if n := len(s.atual.Load().comboios); n != 0 {
		t.Errorf("encontro de uma vez só não é comboio; achou %d", n)
	}
}

func TestOnibusLongeNaoFormamComboio(t *testing.T) {
	s := novoServidor(t)
	t0 := time.Date(2026, 12, 15, 15, 0, 0, 0, time.UTC)
	s.Atualizar(frota(t0, map[string][2]float64{"A": {-23.5500, -46.7000}, "B": {-23.5600, -46.7000}}), t0)
	t1 := t0.Add(150 * time.Second)
	s.Atualizar(frota(t1, map[string][2]float64{"A": {-23.5540, -46.7000}, "B": {-23.5640, -46.7000}}), t1)
	if n := len(s.atual.Load().comboios); n != 0 {
		t.Errorf("ônibus a 1,1 km não são comboio; achou %d", n)
	}
}

func TestPoucoHistoricoNaoContaComoRodando(t *testing.T) {
	s := novoServidor(t)
	t0 := time.Date(2026, 12, 15, 15, 0, 0, 0, time.UTC)
	s.Atualizar(frota(t0, map[string][2]float64{"A": {-23.5500, -46.7000}, "B": {-23.5510, -46.7000}}), t0)
	// Só 60 s depois: ainda não dá para dizer que estão rodando.
	t1 := t0.Add(60 * time.Second)
	s.Atualizar(frota(t1, map[string][2]float64{"A": {-23.5540, -46.7000}, "B": {-23.5550, -46.7000}}), t1)
	if n := len(s.atual.Load().comboios); n != 0 {
		t.Errorf("com 60 s de histórico não deveria haver comboio; achou %d", n)
	}
}

func TestComboiosAvisaQuandoAindaNaoSabe(t *testing.T) {
	s := novoServidor(t)
	t0 := time.Now().Add(-10 * time.Minute)
	s.Atualizar(frota(t0, map[string][2]float64{"A": {-23.55, -46.70}}), t0)

	pronto := func() bool {
		_, b := pedir(t, s, "/api/comboios", false)
		var c struct {
			Pronto bool `json:"pronto"`
		}
		if err := json.Unmarshal(b, &c); err != nil {
			t.Fatal(err)
		}
		return c.Pronto
	}
	if pronto() {
		t.Error("logo na primeira coleta não dá para saber")
	}
	t1 := t0.Add(6 * time.Minute)
	s.Atualizar(frota(t1, map[string][2]float64{"A": {-23.56, -46.70}}), t1)
	if !pronto() {
		t.Error("com 6 min de histórico já dá para saber")
	}
}
