package api

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/oguguca/atrasabus/internal/olhovivo"
)

func posicoesTeste() *olhovivo.Posicoes {
	t0 := time.Date(2026, 12, 15, 0, 54, 32, 0, time.UTC)
	return &olhovivo.Posicoes{
		Hora: "21:55",
		Linhas: []olhovivo.Linha{
			{Letreiro: "8319-10", Codigo: 34807, Sentido: 2, TerminalPrincipal: "PQ. SÃO DOMINGOS", TerminalSecundario: "SESC POMPÉIA", Veiculos: []olhovivo.Veiculo{
				{Prefixo: "82779", Acessivel: true, Horario: t0, Lat: -23.5495, Lon: -46.7419}, // Lapa
				{Prefixo: "82780", Horario: t0, Lat: -23.5300, Lon: -46.6900},                  // Pompéia
			}},
			{Letreiro: "6450-10", Codigo: 1250, Sentido: 1, TerminalPrincipal: "TERM. GRAJAÚ", TerminalSecundario: "TERM. BANDEIRA", Veiculos: []olhovivo.Veiculo{
				{Prefixo: "61001", Horario: t0, Lat: -23.7800, Lon: -46.6900}, // Grajaú
			}},
		},
	}
}

func novoServidor(t *testing.T) *Servidor {
	t.Helper()
	return Novo(90*time.Second, &fonteFalsa{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func pedir(t *testing.T, s *Servidor, alvo string, gzipOk bool) (*http.Response, []byte) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, alvo, nil)
	if gzipOk {
		req.Header.Set("Accept-Encoding", "gzip")
	}
	rec := httptest.NewRecorder()
	s.Rotas().ServeHTTP(rec, req)
	resp := rec.Result()
	var corpo io.Reader = resp.Body
	if resp.Header.Get("Content-Encoding") == "gzip" {
		gz, err := gzip.NewReader(resp.Body)
		if err != nil {
			t.Fatalf("gzip inválido: %v", err)
		}
		corpo = gz
	}
	b, err := io.ReadAll(corpo)
	if err != nil {
		t.Fatal(err)
	}
	return resp, b
}

func TestSemColetaResponde503(t *testing.T) {
	s := novoServidor(t)
	for _, rota := range []string{"/api/posicoes", "/api/saude"} {
		resp, _ := pedir(t, s, rota, false)
		if resp.StatusCode != http.StatusServiceUnavailable {
			t.Errorf("%s: status %d, queria 503", rota, resp.StatusCode)
		}
	}
}

func TestPosicoesTodasComGzip(t *testing.T) {
	s := novoServidor(t)
	s.Atualizar(posicoesTeste(), time.Now())

	resp, b := pedir(t, s, "/api/posicoes", true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if resp.Header.Get("Content-Encoding") != "gzip" {
		t.Errorf("esperava resposta comprimida")
	}
	var c corpoPosicoes
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatalf("JSON inválido: %v", err)
	}
	if c.Total != 3 || len(c.Veiculos) != 3 {
		t.Fatalf("total %d, veículos %d; queria 3", c.Total, len(c.Veiculos))
	}
	v := c.Veiculos[0]
	if v[0] != "82779" || v[1] != "8319-10" || v[2] != float64(34807) || v[4] != "SESC POMPÉIA" || v[8] != true {
		t.Errorf("primeiro veículo inesperado: %v", v)
	}
	if int64(v[7].(float64)) != time.Date(2026, 12, 15, 0, 54, 32, 0, time.UTC).Unix() {
		t.Errorf("horário inesperado: %v", v[6])
	}
}

func TestPosicoesFiltraPorBBox(t *testing.T) {
	s := novoServidor(t)
	s.Atualizar(posicoesTeste(), time.Now())

	// Caixa em volta da zona oeste: pega Lapa e Pompéia, não Grajaú.
	_, b := pedir(t, s, "/api/posicoes?bbox=-46.80,-23.60,-46.60,-23.50", false)
	var c corpoPosicoes
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	if c.Total != 2 {
		t.Errorf("total %d, queria 2", c.Total)
	}
	if c.Cidade != 3 {
		t.Errorf("total_cidade %d, queria 3", c.Cidade)
	}
}

func TestPosicoesFiltraPorLinha(t *testing.T) {
	s := novoServidor(t)
	s.Atualizar(posicoesTeste(), time.Now())

	_, b := pedir(t, s, "/api/posicoes?linha=1250", false)
	var c corpoPosicoes
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	if c.Total != 1 || c.Veiculos[0][4] != "TERM. GRAJAÚ" {
		t.Errorf("linha 1250: %+v", c)
	}
	if resp, _ := pedir(t, s, "/api/posicoes?linha=abc", false); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("linha inválida: status %d, queria 400", resp.StatusCode)
	}
}

func TestBBoxInvalida(t *testing.T) {
	s := novoServidor(t)
	s.Atualizar(posicoesTeste(), time.Now())
	for _, bb := range []string{"1,2,3", "a,b,c,d", "-46.6,-23.5,-46.8,-23.6"} {
		resp, _ := pedir(t, s, "/api/posicoes?bbox="+bb, false)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("bbox %q: status %d, queria 400", bb, resp.StatusCode)
		}
	}
}

func TestSaude(t *testing.T) {
	s := novoServidor(t)

	s.Atualizar(posicoesTeste(), time.Now())
	if resp, _ := pedir(t, s, "/api/saude", false); resp.StatusCode != http.StatusOK {
		t.Errorf("coleta recente: status %d, queria 200", resp.StatusCode)
	}

	s.Atualizar(posicoesTeste(), time.Now().Add(-5*time.Minute))
	if resp, _ := pedir(t, s, "/api/saude", false); resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("coleta velha: status %d, queria 503", resp.StatusCode)
	}
}
