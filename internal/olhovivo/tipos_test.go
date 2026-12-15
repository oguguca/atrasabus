package olhovivo

import (
	"testing"
	"time"
)

func TestDecodificar(t *testing.T) {
	// Formato baseado na documentação v2.1. O prefixo aparece como número num
	// veículo e como texto no outro, para cobrir as duas formas.
	bruto := []byte(`{
		"hr": "22:20",
		"l": [{
			"c": "8000-10", "cl": 1273, "sl": 1,
			"lt0": "PCA. RAMOS DE AZEVEDO", "lt1": "TERMINAL LAPA", "qv": 2,
			"vs": [
				{"p": 11433, "a": true, "ta": "2026-12-11T01:20:05Z", "py": -23.5402, "px": -46.6345},
				{"p": "11434", "a": false, "ta": "2026-12-11T01:19:58Z", "py": -23.5410, "px": -46.6351}
			]
		}]
	}`)

	p, err := Decodificar(bruto)
	if err != nil {
		t.Fatalf("Decodificar: %v", err)
	}
	if p.Hora != "22:20" || len(p.Linhas) != 1 {
		t.Fatalf("cabeçalho inesperado: %+v", p)
	}

	l := p.Linhas[0]
	if l.Letreiro != "8000-10" || l.Codigo != 1273 || l.Sentido != 1 {
		t.Errorf("linha inesperada: %+v", l)
	}
	if p.TotalVeiculos() != 2 {
		t.Errorf("TotalVeiculos = %d, esperava 2", p.TotalVeiculos())
	}

	v := l.Veiculos[0]
	if v.Prefixo != "11433" || l.Veiculos[1].Prefixo != "11434" {
		t.Errorf("prefixos inesperados: %q %q", v.Prefixo, l.Veiculos[1].Prefixo)
	}
	if !v.Acessivel || v.Lat != -23.5402 || v.Lon != -46.6345 {
		t.Errorf("veículo inesperado: %+v", v)
	}
	if want := time.Date(2026, 12, 11, 1, 20, 5, 0, time.UTC); !v.Horario.Equal(want) {
		t.Errorf("Horario = %v, esperava %v", v.Horario, want)
	}
}

func TestDecodificarJSONInvalido(t *testing.T) {
	if _, err := Decodificar([]byte(`<html>erro</html>`)); err == nil {
		t.Fatal("esperava erro para JSON inválido")
	}
}

// lt0 e lt1 são as pontas fixas da linha; o destino depende do sentido.
// Medido nos dados reais: os ônibus da 875A-10 (lt0 PERDIZES, lt1 AEROPORTO)
// no sentido 1 andam para o norte, rumo a Perdizes; no sentido 2, para o sul.
func TestDestinoDependeDoSentido(t *testing.T) {
	ida := Linha{Sentido: 1, TerminalPrincipal: "PERDIZES", TerminalSecundario: "AEROPORTO"}
	volta := Linha{Sentido: 2, TerminalPrincipal: "PERDIZES", TerminalSecundario: "AEROPORTO"}
	if ida.Destino() != "PERDIZES" || ida.Origem() != "AEROPORTO" {
		t.Errorf("sentido 1: destino %q, origem %q", ida.Destino(), ida.Origem())
	}
	if volta.Destino() != "AEROPORTO" || volta.Origem() != "PERDIZES" {
		t.Errorf("sentido 2: destino %q, origem %q", volta.Destino(), volta.Origem())
	}
}
