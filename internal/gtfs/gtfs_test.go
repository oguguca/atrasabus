package gtfs

import (
	"testing"
	"time"
)

func carregarExemplo(t *testing.T) *Feed {
	t.Helper()
	f, err := DeTextos(Exemplo)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestCarregaParadasELinhas(t *testing.T) {
	f := carregarExemplo(t)
	if len(f.Paradas) != 6 || len(f.Linhas) != 2 {
		t.Fatalf("paradas %d, linhas %d", len(f.Paradas), len(f.Linhas))
	}
	// O BOM do começo do arquivo não pode estragar o nome da coluna.
	if i, ok := f.IndiceParada("A"); !ok || f.Paradas[i].Nome != "Parada A" {
		t.Errorf("parada A não encontrada")
	}
	if f.Linhas[0].Modo() != "onibus" || f.Linhas[1].Modo() != "metro" {
		t.Errorf("modos: %s, %s", f.Linhas[0].Modo(), f.Linhas[1].Modo())
	}
	if pts := f.Formas["s1"]; len(pts) != 3 || pts[0].Lon != -46.64 {
		t.Errorf("forma fora de ordem: %+v", pts)
	}
}

func TestPadroesEFrequencias(t *testing.T) {
	f := carregarExemplo(t)
	if len(f.Padroes) != 2 {
		t.Fatalf("queria 2 padrões (ônibus e metrô), veio %d", len(f.Padroes))
	}
	var onibus, metro *Padrao
	for i := range f.Padroes {
		if f.Linhas[f.Padroes[i].Linha].ID == "8000-10" {
			onibus = &f.Padroes[i]
		} else {
			metro = &f.Padroes[i]
		}
	}
	// 06h às 10h a cada 10 min = 24 saídas.
	if len(onibus.Saidas) != 24 || onibus.Saidas[0].Inicio != 6*3600 || onibus.Saidas[23].Inicio != 9*3600+50*60 {
		t.Errorf("saídas do ônibus: %d, primeira %d", len(onibus.Saidas), onibus.Saidas[0].Inicio)
	}
	// B não tem horário: fica no meio do caminho (5 min).
	if onibus.Chegada[1] != 300 || onibus.Chegada[2] != 600 {
		t.Errorf("tempos do ônibus: %v", onibus.Chegada)
	}
	// As três viagens do metrô têm os mesmos tempos: um padrão só.
	if len(metro.Saidas) != 3 || metro.Partida[1] != 150 {
		t.Errorf("metrô: saídas %d, partida em M2 %d", len(metro.Saidas), metro.Partida[1])
	}
}

func TestServicosAtivos(t *testing.T) {
	f := carregarExemplo(t)
	sp := time.FixedZone("SP", -3*3600)
	quarta := time.Date(2026, 12, 16, 12, 0, 0, 0, sp)
	natal := time.Date(2026, 12, 25, 12, 0, 0, 0, sp) // sexta, mas feriado
	if a := f.ServicosAtivos(quarta); !a["U"] || a["D"] {
		t.Errorf("quarta: %v", a)
	}
	if a := f.ServicosAtivos(natal); a["U"] || !a["D"] {
		t.Errorf("natal: %v", a)
	}
}

func TestSegundos(t *testing.T) {
	casos := map[string]int32{"00:00:00": 0, "06:10:00": 22200, "25:30:15": 91815}
	for s, quer := range casos {
		if v, ok := Segundos(s); !ok || v != quer {
			t.Errorf("Segundos(%q) = %d, %v", s, v, ok)
		}
	}
	for _, s := range []string{"", "6:10", "aa:00:00", "10:61:00"} {
		if _, ok := Segundos(s); ok {
			t.Errorf("Segundos(%q) deveria falhar", s)
		}
	}
}
