package lugares

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func nominatimFalso(t *testing.T, pedidos *atomic.Int32, horarios chan<- time.Time) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pedidos.Add(1)
		if horarios != nil {
			horarios <- time.Now()
		}
		if r.Header.Get("User-Agent") != "teste/1.0" {
			t.Errorf("User-Agent %q", r.Header.Get("User-Agent"))
		}
		q := r.URL.Query()
		if q.Get("bounded") != "1" || q.Get("viewbox") == "" || q.Get("countrycodes") != "br" {
			t.Errorf("busca deveria ficar presa a SP: %v", q)
		}
		w.Write([]byte(`[{"name":"Parque Ibirapuera","lat":"-23.5874","lon":"-46.6576",
			"display_name":"Parque Ibirapuera, Avenida Pedro Álvares Cabral, Vila Mariana, São Paulo, Região Imediata de São Paulo, Região Metropolitana de São Paulo, São Paulo, Região Sudeste, 04094-050, Brasil"}]`))
	}))
}

func TestBuscarECache(t *testing.T) {
	var pedidos atomic.Int32
	srv := nominatimFalso(t, &pedidos, nil)
	defer srv.Close()
	b := Novo(srv.URL, "teste/1.0")

	ls, err := b.Buscar(context.Background(), "  parque   ibirapuera ")
	if err != nil {
		t.Fatal(err)
	}
	if len(ls) != 1 || ls[0].Nome != "Parque Ibirapuera" || ls[0].Lat != -23.5874 {
		t.Fatalf("resultado: %+v", ls)
	}
	if ls[0].Endereco != "Avenida Pedro Álvares Cabral, Vila Mariana, São Paulo" {
		t.Errorf("endereço: %q", ls[0].Endereco)
	}
	if _, err := b.Buscar(context.Background(), "Parque Ibirapuera"); err != nil {
		t.Fatal(err)
	}
	if pedidos.Load() != 1 {
		t.Errorf("segunda busca igual deveria vir do cache; houve %d pedidos", pedidos.Load())
	}
}

func TestUmPedidoPorSegundo(t *testing.T) {
	var pedidos atomic.Int32
	horarios := make(chan time.Time, 2)
	srv := nominatimFalso(t, &pedidos, horarios)
	defer srv.Close()
	b := Novo(srv.URL, "teste/1.0")

	b.Buscar(context.Background(), "lugar um")
	b.Buscar(context.Background(), "lugar dois")
	a, c := <-horarios, <-horarios
	if d := c.Sub(a); d < time.Second {
		t.Errorf("pedidos com %v de intervalo; o Nominatim pede no mínimo 1 s", d)
	}
}

func TestRepetido(t *testing.T) {
	// O Nominatim devolveu a Estação Butantã duas vezes (estação e prédio), a ~40 m.
	ja := []Lugar{{Nome: "Estação Butantã", Lat: -23.5717, Lon: -46.7081}}
	casos := []struct {
		nome string
		l    Lugar
		quer bool
	}{
		{"mesmo nome, perto", Lugar{Nome: "estação butantã", Lat: -23.5720, Lon: -46.7084}, true},
		{"mesmo nome, longe", Lugar{Nome: "Estação Butantã", Lat: -23.5800, Lon: -46.7081}, false},
		{"outro nome, perto", Lugar{Nome: "Shopping Butantã", Lat: -23.5720, Lon: -46.7084}, false},
	}
	for _, c := range casos {
		if got := repetido(ja, c.l); got != c.quer {
			t.Errorf("%s: repetido = %v, quer %v", c.nome, got, c.quer)
		}
	}
}

func TestTextoInvalido(t *testing.T) {
	b := Novo("http://nao-usado", "teste/1.0")
	for _, s := range []string{"", "ab", string(make([]byte, 200))} {
		if _, err := b.Buscar(context.Background(), s); err != ErrTextoInvalido {
			t.Errorf("%q: erro %v", s, err)
		}
	}
}
