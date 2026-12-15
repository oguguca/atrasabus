package api

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/oguguca/atrasabus/internal/olhovivo"
)

// frota de n ônibus com GPS em t, mais os extras.
func frotaCom(n int, t time.Time, extras ...olhovivo.Veiculo) *olhovivo.Posicoes {
	vs := make([]olhovivo.Veiculo, 0, n+len(extras))
	for i := 0; i < n; i++ {
		vs = append(vs, olhovivo.Veiculo{Prefixo: olhovivo.Prefixo(fmt.Sprint(10000 + i)), Horario: t.Add(-time.Duration(i%45) * time.Second), Lat: -23.55, Lon: -46.63})
	}
	vs = append(vs, extras...)
	return &olhovivo.Posicoes{Hora: t.Format("15:04"), Linhas: []olhovivo.Linha{{Letreiro: "8000-10", Codigo: 8000, Sentido: 1, TerminalPrincipal: "A", TerminalSecundario: "B", Veiculos: vs}}}
}

type respostaPosicoes struct {
	Total      int      `json:"total"`
	Cidade     int      `json:"total_cidade"`
	Referencia int64    `json:"referencia_gps"`
	Campos     []string `json:"campos"`
	Veiculos   [][]any  `json:"veiculos"`
}

func lerPosicoes(t *testing.T, s *Servidor) respostaPosicoes {
	t.Helper()
	_, corpo := pedir(t, s, "/api/posicoes?linha=8000", false)
	var r respostaPosicoes
	if err := json.Unmarshal(corpo, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestGPSVelhoNaoAparece(t *testing.T) {
	s := novoServidor(t)
	agora := time.Date(2026, 12, 15, 20, 9, 50, 0, time.UTC)
	// Medido: a SPTrans manda a última posição de quem parou de transmitir,
	// até de 3 h atrás.
	s.Atualizar(frotaCom(40, agora,
		olhovivo.Veiculo{Prefixo: "velho3h", Horario: agora.Add(-182 * time.Minute), Lat: -23.5, Lon: -46.6},
		olhovivo.Veiculo{Prefixo: "velho4min", Horario: agora.Add(-4 * time.Minute), Lat: -23.5, Lon: -46.6},
		olhovivo.Veiculo{Prefixo: "atrasado2min", Horario: agora.Add(-2 * time.Minute), Lat: -23.5, Lon: -46.6},
	), agora.Add(2*time.Second))

	r := lerPosicoes(t, s)
	presentes := map[string]bool{}
	for _, v := range r.Veiculos {
		presentes[v[0].(string)] = true
	}
	if presentes["velho3h"] || presentes["velho4min"] {
		t.Errorf("ônibus com GPS de mais de 3 min não deveria aparecer: %v", presentes)
	}
	if !presentes["atrasado2min"] {
		t.Error("ônibus com GPS de 2 min ainda deveria aparecer")
	}
	if r.Total != 41 || r.Cidade != 41 {
		t.Errorf("total %d, total_cidade %d; queria 41 e 41 (sem os de GPS velho)", r.Total, r.Cidade)
	}
}

func TestReferenciaGPSNaoDependeDoRelogioDoServidor(t *testing.T) {
	s := novoServidor(t)
	agora := time.Date(2026, 12, 15, 20, 9, 50, 0, time.UTC)
	// Relógio do servidor 10 min adiantado e um ônibus com relógio 1 h
	// adiantado: nenhum dos dois pode fazer a frota inteira parecer velha.
	s.Atualizar(frotaCom(40, agora,
		olhovivo.Veiculo{Prefixo: "relogio-doido", Horario: agora.Add(time.Hour), Lat: -23.5, Lon: -46.6},
	), agora.Add(10*time.Minute))

	r := lerPosicoes(t, s)
	if r.Total != 41 {
		t.Fatalf("total %d; queria 41 (frota inteira)", r.Total)
	}
	if d := agora.Unix() - r.Referencia; d < 0 || d > 45 {
		t.Errorf("referencia_gps %d s antes do horário da frota; queria entre 0 e 45", d)
	}
}
