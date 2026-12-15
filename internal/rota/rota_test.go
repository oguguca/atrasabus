package rota

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/oguguca/atrasabus/internal/gtfs"
)

func planejador(t *testing.T) *Planejador {
	t.Helper()
	f, err := gtfs.DeTextos(gtfs.Exemplo)
	if err != nil {
		t.Fatal(err)
	}
	return Novo(f)
}

var (
	pontoA  = Coordenada{-23.5500, -46.6400}
	pontoM3 = Coordenada{-23.5300, -46.6000}
)

func quando(dia, hora, minuto int) time.Time {
	return time.Date(2026, 12, dia, hora, minuto, 0, 0, fusoSP)
}

func TestOnibusBaldeacaoAPeEMetro(t *testing.T) {
	p := planejador(t)
	ops, err := p.Planejar(pontoA, pontoM3, quando(16, 6, 45)) // quarta-feira
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != 1 {
		t.Fatalf("queria 1 opção, veio %d: %+v", len(ops), ops)
	}
	op := ops[0]
	// Ônibus das 06:50 chega em C às 07:00; a pé até M1 (~100 m) e folga de
	// troca: perde nada, pega o metrô das 07:05 e chega em M3 às 07:10.
	if op.Conducoes != 2 || !op.Chegada.Equal(quando(16, 7, 10)) {
		t.Fatalf("conduções %d, chegada %v", op.Conducoes, op.Chegada)
	}
	modos := ""
	for _, tr := range op.Trechos {
		modos += tr.Modo + " "
	}
	if modos != "onibus a_pe metro " {
		t.Fatalf("trechos: %s", modos)
	}
	bus, metro := op.Trechos[0], op.Trechos[2]
	if bus.Linha.Codigo != "8000-10" || bus.De.ParadaID != "A" || bus.Para.ParadaID != "C" || bus.Paradas != 2 {
		t.Errorf("ônibus: %+v", bus)
	}
	if !bus.Saida.Equal(quando(16, 6, 50)) {
		t.Errorf("ônibus sai %v, queria 06:50", bus.Saida)
	}
	if metro.Linha.Codigo != "L1" || metro.Linha.Cor != "0455A1" || !metro.Saida.Equal(quando(16, 7, 5)) {
		t.Errorf("metrô: %+v", metro)
	}
	if len(bus.Desenho) != 3 {
		t.Errorf("desenho do ônibus devia seguir o shape (3 pontos), veio %d", len(bus.Desenho))
	}
	if op.CaminhadaM < 90 || op.CaminhadaM > 110 {
		t.Errorf("caminhada %d m, queria ~100", op.CaminhadaM)
	}
}

func TestSemServicoNoFeriado(t *testing.T) {
	p := planejador(t)
	ops, err := p.Planejar(pontoA, pontoM3, quando(25, 6, 45)) // Natal: sem serviço U
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != 0 {
		t.Errorf("no Natal não há viagem; veio %+v", ops)
	}
}

func TestPertoOfereceIrAPe(t *testing.T) {
	p := planejador(t)
	ops, err := p.Planejar(pontoA, Coordenada{-23.5500, -46.6350}, quando(16, 8, 0)) // ~510 m
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) == 0 || ops[0].Conducoes != 0 || ops[0].Trechos[0].Modo != "a_pe" {
		t.Fatalf("queria ir a pé primeiro: %+v", ops)
	}
}

func TestForaDaArea(t *testing.T) {
	p := planejador(t)
	rio := Coordenada{-22.9068, -43.1729}
	if _, err := p.Planejar(rio, pontoM3, quando(16, 8, 0)); !errors.Is(err, ErrForaDaArea) {
		t.Errorf("queria ErrForaDaArea, veio %v", err)
	}
}

func TestViagemDaVesperaDepoisDaMeiaNoite(t *testing.T) {
	ex := map[string]string{}
	for k, v := range gtfs.Exemplo {
		ex[k] = v
	}
	// Ônibus da noite de terça: sai 23:50 e chega 24:00 (meia-noite de quarta).
	ex["frequencies.txt"] = "trip_id,start_time,end_time,headway_secs\n8000-10-0,23:50:00,24:30:00,1200\n"
	f, err := gtfs.DeTextos(ex)
	if err != nil {
		t.Fatal(err)
	}
	p := Novo(f)
	c := Coordenada{-23.5500, -46.6200}                 // parada C
	ops, err := p.Planejar(pontoA, c, quando(16, 0, 5)) // quarta, 00:05
	if err != nil {
		t.Fatal(err)
	}
	var achou bool
	for _, op := range ops {
		if op.Conducoes == 1 && op.Trechos[0].Saida.Equal(quando(16, 0, 10)) {
			achou = true // viagem das 24:10 de terça = 00:10 de quarta
		}
	}
	if !achou {
		t.Errorf("queria a viagem das 00:10 vinda da terça: %+v", ops)
	}
}

func TestEnxugar(t *testing.T) {
	saida := time.Date(2026, 12, 15, 10, 0, 0, 0, fusoSP)
	op := func(conducoes, minutos int) Opcao {
		return Opcao{Saida: saida, Chegada: saida.Add(time.Duration(minutos) * time.Minute), Minutos: minutos, Conducoes: conducoes}
	}
	casos := []struct {
		nome    string
		entrada []Opcao
		fica    []int // minutos das opções que sobram, da que tem menos conduções à que tem mais
	}{
		// 3 conduções ganhando 1 min das de 2 não compensa; 2 ganhando 8 das de 1 compensa.
		{"ganho pequeno", []Opcao{op(3, 40), op(2, 41), op(1, 49)}, []int{49, 41}},
		// 1 condução em 128 min contra 40 min com 2: lenta demais.
		{"lenta demais", []Opcao{op(2, 40), op(1, 128)}, []int{40}},
		// Ir a pé fica mesmo sendo lento.
		{"a pé fica", []Opcao{op(0, 45), op(1, 15)}, []int{45, 15}},
		// Ônibus que só ganha 3 min de ir a pé sai.
		{"a pé quase igual", []Opcao{op(0, 30), op(1, 27)}, []int{30}},
	}
	for _, c := range casos {
		var got []int
		for _, o := range enxugar(c.entrada) {
			got = append(got, o.Minutos)
		}
		if fmt.Sprint(got) != fmt.Sprint(c.fica) {
			t.Errorf("%s: ficou %v, queria %v", c.nome, got, c.fica)
		}
	}
}

// comLinhaLenta devolve o Exemplo com uma segunda linha de metrô (L3) de M1
// a M3 passando por M4, que sai de M1 às 07:08 e chega em M3 em chegaM3.
func comLinhaLenta(t *testing.T, chegaM3 string) *Planejador {
	t.Helper()
	ex := map[string]string{}
	for k, v := range gtfs.Exemplo {
		ex[k] = v
	}
	ex["stops.txt"] += "M4,Estação Quatro,,-23.5450,-46.6150\n"
	ex["routes.txt"] += "L3,1,L3,Vermelha,1,EE372F,FFFFFF\n"
	ex["trips.txt"] += "L3,U,L3-a,Estação Três,0,\n"
	ex["stop_times.txt"] += "L3-a,07:08:00,07:08:00,M1,1\nL3-a,07:14:00,07:14:00,M4,2\nL3-a," + chegaM3 + "," + chegaM3 + ",M3,3\n"
	f, err := gtfs.DeTextos(ex)
	if err != nil {
		t.Fatal(err)
	}
	return Novo(f)
}

func linhasDa(op Opcao) string {
	var s []string
	for _, tr := range op.Trechos {
		if tr.Linha != nil {
			s = append(s, tr.Linha.Codigo)
		}
	}
	return fmt.Sprint(s)
}

func TestAlternativaComOutraLinha(t *testing.T) {
	// L1 chega 07:10; a L3, mais lenta, chega 07:20. Quem prefere a L3
	// precisa vê-la como opção, mesmo sem ser a mais rápida.
	ops, err := comLinhaLenta(t, "07:20:00").Planejar(pontoA, pontoM3, quando(16, 6, 45))
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != 2 || linhasDa(ops[0]) != "[8000-10 L1]" || linhasDa(ops[1]) != "[8000-10 L3]" {
		for _, op := range ops {
			t.Logf("%v chega %v", linhasDa(op), op.Chegada.Format("15:04"))
		}
		t.Fatalf("queria a rota pela L1 e a alternativa pela L3")
	}
	if !ops[1].Chegada.Equal(quando(16, 7, 20)) {
		t.Errorf("alternativa chega %v, queria 07:20", ops[1].Chegada)
	}
}

func TestAlternativaLentaDemaisNaoAparece(t *testing.T) {
	// 25 min de viagem: alternativa só até 1,5 × 25 + 10 = 47 min (07:32).
	ops, err := comLinhaLenta(t, "07:40:00").Planejar(pontoA, pontoM3, quando(16, 6, 45))
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != 1 {
		t.Errorf("queria só a rota pela L1, veio %d opções", len(ops))
	}
}
