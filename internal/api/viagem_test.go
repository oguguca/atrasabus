package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/oguguca/atrasabus/internal/gtfs"
	"github.com/oguguca/atrasabus/internal/lugares"
	"github.com/oguguca/atrasabus/internal/rota"
)

type lugaresFalsos struct{}

func (lugaresFalsos) Buscar(_ context.Context, texto string) ([]lugares.Lugar, error) {
	if len(texto) < 3 {
		return nil, lugares.ErrTextoInvalido
	}
	return []lugares.Lugar{{Nome: "Estação Três", Lat: -23.53, Lon: -46.60}}, nil
}

// lugaresSoCertos só acha o texto escrito certo, como o Nominatim.
type lugaresSoCertos struct{ pedidos *[]string }

func (b lugaresSoCertos) Buscar(_ context.Context, texto string) ([]lugares.Lugar, error) {
	*b.pedidos = append(*b.pedidos, texto)
	if texto == "Parque Ibirapuera" {
		return []lugares.Lugar{{Nome: "Parque Ibirapuera", Lat: -23.587, Lon: -46.658}}, nil
	}
	return nil, nil
}

func TestLugaresCorrigeErroDeDigitacao(t *testing.T) {
	s := novoServidor(t)
	var pedidos []string
	s.DefinirLugares(lugaresSoCertos{&pedidos})
	s.DefinirCorretor(lugares.NovoCorretor([]string{"Av. Ibirapuera", "Parque Ibirapuera"}))
	_, b := pedir(t, s, "/api/lugares?q=Parque+Ibiapuera", false)
	var r struct {
		Lugares   []lugares.Lugar `json:"lugares"`
		Corrigido string          `json:"corrigido"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Lugares) != 1 || r.Corrigido != "Parque Ibirapuera" {
		t.Errorf("resposta %s", b)
	}
	if len(pedidos) != 2 {
		t.Errorf("pedidos %q", pedidos)
	}
	// Escrito certo: uma busca só, sem "corrigido".
	pedidos = nil
	_, b = pedir(t, s, "/api/lugares?q=Parque+Ibirapuera", false)
	if strings.Contains(string(b), "corrigido") || len(pedidos) != 1 {
		t.Errorf("texto certo: %s, pedidos %q", b, pedidos)
	}
}

type iaFalsa struct{ resposta string }

func (f iaFalsa) Gerar(context.Context, string, string) (string, error) { return f.resposta, nil }

func servidorComRotas(t *testing.T) *Servidor {
	t.Helper()
	s := novoServidor(t)
	f, err := gtfs.DeTextos(gtfs.Exemplo)
	if err != nil {
		t.Fatal(err)
	}
	s.DefinirPlanejador(rota.Novo(f))
	sp := time.FixedZone("SP", -3*3600)
	s.viagem.agora = func() time.Time { return time.Date(2026, 12, 16, 6, 45, 0, 0, sp) }
	return s
}

func decodificar(t *testing.T, b []byte, v any) {
	t.Helper()
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatalf("JSON inválido: %v\n%s", err, b)
	}
}

func TestEstadoESemGTFS(t *testing.T) {
	s := novoServidor(t)
	_, b := pedir(t, s, "/api/viagem/estado", false)
	var e map[string]any
	decodificar(t, b, &e)
	if e["rotas"] != RotasCarregando || e["ia"] != false || e["lugares"] != false {
		t.Errorf("estado inicial: %v", e)
	}
	s.DefinirSituacaoRotas(RotasSemGTFS)
	resp, b := pedir(t, s, "/api/rota?de=-23.55,-46.64&para=-23.53,-46.60", false)
	if resp.StatusCode != http.StatusServiceUnavailable || !strings.Contains(string(b), RotasSemGTFS) {
		t.Errorf("sem GTFS: %d %s", resp.StatusCode, b)
	}
}

func TestRotaComGTFS(t *testing.T) {
	s := servidorComRotas(t)
	resp, b := pedir(t, s, "/api/rota?de=-23.55,-46.64&para=-23.53,-46.60", true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, b)
	}
	var c struct {
		Opcoes []rota.Opcao `json:"opcoes"`
	}
	decodificar(t, b, &c)
	if len(c.Opcoes) != 1 || c.Opcoes[0].Conducoes != 2 || c.Opcoes[0].Trechos[0].Linha.Codigo != "8000-10" {
		t.Errorf("opções: %+v", c.Opcoes)
	}
	for _, q := range []string{"de=x&para=-23.53,-46.60", "de=-22.90,-43.17&para=-23.53,-46.60", "de=-23.55,-46.64"} {
		if resp, _ := pedir(t, s, "/api/rota?"+q, false); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: status %d, queria 400", q, resp.StatusCode)
		}
	}
}

func TestLugares(t *testing.T) {
	s := novoServidor(t)
	if resp, _ := pedir(t, s, "/api/lugares?q=estacao", false); resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("sem busca ligada: status %d", resp.StatusCode)
	}
	s.DefinirLugares(lugaresFalsos{})
	resp, b := pedir(t, s, "/api/lugares?q=estacao", false)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), "Estação Três") {
		t.Errorf("busca: %d %s", resp.StatusCode, b)
	}
	if resp, _ := pedir(t, s, "/api/lugares?q=ab", false); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("texto curto: status %d", resp.StatusCode)
	}
}

func explicar(t *testing.T, s *Servidor) (*http.Response, []byte) {
	t.Helper()
	_, b := pedir(t, s, "/api/rota?de=-23.55,-46.64&para=-23.53,-46.60", false)
	var c struct {
		Opcoes []json.RawMessage `json:"opcoes"`
	}
	decodificar(t, b, &c)
	corpo := []byte(`{"destino":"Estação Três","opcao":` + string(c.Opcoes[0]) + `}`)
	req := httptest.NewRequest(http.MethodPost, "/api/rota/explicar", bytes.NewReader(corpo))
	rec := httptest.NewRecorder()
	s.Rotas().ServeHTTP(rec, req)
	return rec.Result(), rec.Body.Bytes()
}

func TestExplicar(t *testing.T) {
	s := servidorComRotas(t)
	if resp, _ := explicar(t, s); resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("sem IA: status %d", resp.StatusCode)
	}

	s.DefinirIA(iaFalsa{"1. Pegue o 8000-10 na Parada A.\n2. Pegue a Linha 1."}, func() string { return "gemini-teste" })
	resp, b := explicar(t, s)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), "gemini-teste") {
		t.Errorf("explicação: %d %s", resp.StatusCode, b)
	}

	s2 := servidorComRotas(t)
	s2.DefinirIA(iaFalsa{"1. Pegue o 6450-10."}, nil)
	if resp, b := explicar(t, s2); resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(b), "inventou") {
		t.Errorf("linha inventada: %d %s", resp.StatusCode, b)
	}
}

func TestLimitador(t *testing.T) {
	l := limitador{porMinuto: 2}
	if !l.permitir() || !l.permitir() || l.permitir() {
		t.Error("deveria deixar 2 e barrar a 3ª")
	}
}
