package api

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/oguguca/atrasabus/internal/olhovivo"
)

// frota com um ônibus em (lat, lon), posição informada em t.
func umOnibus(prefixo string, t time.Time, lat, lon float64) *olhovivo.Posicoes {
	return &olhovivo.Posicoes{
		Hora: t.Format("15:04"),
		Linhas: []olhovivo.Linha{{Letreiro: "2105-10", Codigo: 2105, Sentido: 1, TerminalPrincipal: "LGO. DA CONCÓRDIA", TerminalSecundario: "JD. FILHOS DA TERRA",
			Veiculos: []olhovivo.Veiculo{{Prefixo: olhovivo.Prefixo(prefixo), Horario: t, Lat: lat, Lon: lon}}}},
	}
}

func paradoDesde(t *testing.T, s *Servidor) int64 {
	t.Helper()
	_, corpo := pedir(t, s, "/api/posicoes?linha=2105", false)
	var r struct {
		Campos   []string `json:"campos"`
		Veiculos [][]any  `json:"veiculos"`
	}
	if err := json.Unmarshal(corpo, &r); err != nil {
		t.Fatal(err)
	}
	for i, c := range r.Campos {
		if c == "parado_desde" {
			return int64(r.Veiculos[0][i].(float64))
		}
	}
	t.Fatal(`resposta sem o campo "parado_desde"`)
	return 0
}

func TestOnibusParadoHaMuitoTempo(t *testing.T) {
	s := novoServidor(t)
	t0 := time.Date(2026, 12, 15, 18, 51, 0, 0, time.UTC)

	// No mesmo ponto (a SPTrans repete a coordenada, às vezes mexe uns
	// metros) por 9 min: ainda não conta como parado.
	for m := 0; m <= 9; m++ {
		s.Atualizar(umOnibus("22007", t0.Add(time.Duration(m)*time.Minute), -23.45182, -46.58542+float64(m%2)*0.0002), t0.Add(time.Duration(m)*time.Minute))
	}
	if d := paradoDesde(t, s); d != 0 {
		t.Fatalf("parado há 9 min: parado_desde = %d, queria 0", d)
	}

	// 12 min no mesmo lugar: parado desde a primeira posição ali.
	s.Atualizar(umOnibus("22007", t0.Add(12*time.Minute), -23.45182, -46.58542), t0.Add(12*time.Minute))
	if d := paradoDesde(t, s); d != t0.Unix() {
		t.Fatalf("parado há 12 min: parado_desde = %d, queria %d", d, t0.Unix())
	}

	// Some da resposta por uns minutos e volta no mesmo lugar: continua parado
	// desde o começo.
	s.Atualizar(&olhovivo.Posicoes{Hora: "16:05"}, t0.Add(14*time.Minute))
	s.Atualizar(umOnibus("22007", t0.Add(16*time.Minute), -23.45182, -46.58542), t0.Add(16*time.Minute))
	if d := paradoDesde(t, s); d != t0.Unix() {
		t.Fatalf("depois de sumir e voltar: parado_desde = %d, queria %d", d, t0.Unix())
	}

	// Saiu andando (300 m): rodando de novo.
	s.Atualizar(umOnibus("22007", t0.Add(17*time.Minute), -23.45452, -46.58542), t0.Add(17*time.Minute))
	if d := paradoDesde(t, s); d != 0 {
		t.Fatalf("andou 300 m: parado_desde = %d, queria 0", d)
	}
}

func TestAquecerComColetasDoDisco(t *testing.T) {
	s := novoServidor(t)
	t0 := time.Date(2026, 12, 15, 19, 50, 0, 0, time.UTC)
	// 12 min de coletas antigas (do disco), a cada 30 s, ônibus no mesmo lugar.
	for seg := 0; seg <= 12*60; seg += 30 {
		instante := t0.Add(time.Duration(seg) * time.Second)
		s.Aquecer(umOnibus("22007", instante, -23.45182, -46.58542), instante)
	}
	// Coleta do disco nunca vai para o mapa: só a ao vivo.
	if resp, _ := pedir(t, s, "/api/posicoes", false); resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("só com coletas do disco, /api/posicoes respondeu %d; queria 503", resp.StatusCode)
	}

	// Primeira coleta ao vivo depois de reiniciar: já sabe que está parado
	// desde o início, sem esperar mais 10 min.
	agora := t0.Add(13 * time.Minute)
	s.Atualizar(umOnibus("22007", agora, -23.45182, -46.58542), agora)
	if d := paradoDesde(t, s); d != t0.Unix() {
		t.Fatalf("parado_desde = %d, queria %d (desde a primeira coleta do disco)", d, t0.Unix())
	}
}

func TestOnibusAndandoNaoEParado(t *testing.T) {
	s := novoServidor(t)
	t0 := time.Date(2026, 12, 15, 18, 0, 0, 0, time.UTC)
	// 150 m por minuto, 20 min.
	for m := 0; m <= 20; m++ {
		s.Atualizar(umOnibus("22042", t0.Add(time.Duration(m)*time.Minute), -23.45+float64(m)*0.00135, -46.58), t0.Add(time.Duration(m)*time.Minute))
	}
	if d := paradoDesde(t, s); d != 0 {
		t.Fatalf("ônibus andando: parado_desde = %d, queria 0", d)
	}
}
