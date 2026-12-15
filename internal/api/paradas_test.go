package api

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/oguguca/atrasabus/internal/olhovivo"
)

// fonteFalsa imita a SPTrans: a linha 34807 (8319-10) tem duas paradas, uma
// na Lapa e outra longe; a parada 100 tem previsão.
type fonteFalsa struct {
	chamadasParadas  atomic.Int32
	chamadasPrevisao atomic.Int32
	segurar          chan struct{} // se não for nil, PrevisaoParada espera por ele
}

func (f *fonteFalsa) ParadasPorLinha(_ context.Context, id int) ([]olhovivo.Parada, error) {
	f.chamadasParadas.Add(1)
	if id != 34807 {
		return nil, nil
	}
	return []olhovivo.Parada{
		{Codigo: 100, Nome: "LAPA B/C ", Endereco: "R. GUAICURUS", Lat: -23.5490, Lon: -46.7410},
		{Codigo: 200, Nome: "LONGE", Lat: -23.9000, Lon: -46.9000},
	}, nil
}

func (f *fonteFalsa) PrevisaoParada(_ context.Context, cp int) (*olhovivo.Previsao, error) {
	f.chamadasPrevisao.Add(1)
	if f.segurar != nil {
		<-f.segurar
	}
	return &olhovivo.Previsao{Hora: "23:58", Parada: &olhovivo.ParadaPrevista{
		Codigo: cp, Nome: "LAPA B/C",
		Linhas: []olhovivo.LinhaPrevista{
			{Letreiro: "8319-10", Codigo: 34807, Sentido: 2, TerminalPrincipal: "PQ. SÃO DOMINGOS", TerminalSecundario: "SESC POMPÉIA",
				Veiculos: []olhovivo.VeiculoPrevisto{{Prefixo: "82780", Chegada: "00:06"}, {Prefixo: "82779", Chegada: "00:03"}}},
			{Letreiro: "6450-10", Codigo: 1250, Sentido: 1, TerminalPrincipal: "TERM. GRAJAÚ", TerminalSecundario: "TERM. BANDEIRA",
				Veiculos: []olhovivo.VeiculoPrevisto{{Prefixo: "61001", Chegada: "23:59"}}},
		},
	}}, nil
}

func TestParadasDaArea(t *testing.T) {
	s := novoServidor(t)
	f := s.fonte.(*fonteFalsa)
	s.Atualizar(posicoesTeste(), time.Now())

	pedirParadas := func() []paradaResposta {
		resp, b := pedir(t, s, "/api/paradas?bbox=-46.76,-23.56,-46.72,-23.54", false)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d: %s", resp.StatusCode, b)
		}
		var c struct {
			Completo bool             `json:"completo"`
			Paradas  []paradaResposta `json:"paradas"`
		}
		if err := json.Unmarshal(b, &c); err != nil {
			t.Fatal(err)
		}
		if !c.Completo {
			t.Error("esperava completo")
		}
		return c.Paradas
	}

	ps := pedirParadas()
	if len(ps) != 1 || ps[0].Codigo != 100 || ps[0].Nome != "LAPA B/C" {
		t.Fatalf("paradas: %+v", ps)
	}
	if l := ps[0].Linhas; len(l) != 1 || l[0].Letreiro != "8319-10" || l[0].Destino != "SESC POMPÉIA" {
		t.Errorf("linhas da parada: %+v", l)
	}
	antes := f.chamadasParadas.Load()
	pedirParadas()
	if f.chamadasParadas.Load() != antes {
		t.Error("segundo pedido deveria vir do cache")
	}
}

func TestParadasAreaGrandeDemais(t *testing.T) {
	s := novoServidor(t)
	s.Atualizar(posicoesTeste(), time.Now())
	if resp, _ := pedir(t, s, "/api/paradas?bbox=-46.9,-23.9,-46.5,-23.4", false); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status %d, queria 400", resp.StatusCode)
	}
}

func TestPrevisao(t *testing.T) {
	s := novoServidor(t)
	resp, b := pedir(t, s, "/api/previsao?parada=100", false)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, b)
	}
	var c struct {
		Hora   string          `json:"hora"`
		Linhas []linhaPrevista `json:"linhas"`
	}
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	// 6450 chega em 1 min e vem primeiro; a 8319 tem dois ônibus, em ordem,
	// e a conta passa da meia-noite.
	if len(c.Linhas) != 2 || c.Linhas[0].Letreiro != "6450-10" || c.Linhas[0].Destino != "TERM. GRAJAÚ" {
		t.Fatalf("linhas: %+v", c.Linhas)
	}
	o := c.Linhas[1].Onibus
	if len(o) != 2 || o[0].Prefixo != "82779" || o[0].Minutos != 5 || o[1].Minutos != 8 {
		t.Errorf("ônibus da 8319: %+v", o)
	}
	if resp, _ := pedir(t, s, "/api/previsao?parada=x", false); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("parada inválida: status %d, queria 400", resp.StatusCode)
	}
}

func TestPrevisaoJuntaPedidosIguais(t *testing.T) {
	s := novoServidor(t)
	f := s.fonte.(*fonteFalsa)
	f.segurar = make(chan struct{})

	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			pedir(t, s, "/api/previsao?parada=100", false)
		}()
	}
	time.Sleep(50 * time.Millisecond)
	close(f.segurar)
	wg.Wait()
	if n := f.chamadasPrevisao.Load(); n != 1 {
		t.Errorf("5 pedidos iguais viraram %d chamadas à SPTrans, queria 1", n)
	}
}

func TestMinutosEntre(t *testing.T) {
	casos := []struct {
		de, ate string
		quer    int
		ok      bool
	}{
		{"22:39", "22:41", 2, true},
		{"23:58", "00:03", 5, true},
		{"22:41", "22:39", 0, true}, // já passou
		{"22:39", "x", 0, false},
	}
	for _, c := range casos {
		got, ok := minutosEntre(c.de, c.ate)
		if got != c.quer || ok != c.ok {
			t.Errorf("minutosEntre(%q, %q) = %d, %v; queria %d, %v", c.de, c.ate, got, ok, c.quer, c.ok)
		}
	}
}
