package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/oguguca/atrasabus/internal/olhovivo"
)

func posicoesDeRota() *olhovivo.Posicoes {
	t0 := time.Date(2026, 12, 15, 21, 0, 0, 0, time.UTC)
	v := func(p string) []olhovivo.Veiculo {
		return []olhovivo.Veiculo{{Prefixo: olhovivo.Prefixo(p), Horario: t0, Lat: -23.5, Lon: -46.6}}
	}
	return &olhovivo.Posicoes{Hora: "18:00", Linhas: []olhovivo.Linha{
		{Letreiro: "1701-21", Codigo: 100, Sentido: 1, TerminalPrincipal: "METRÔ TUCURUVI", TerminalSecundario: "JOVA RURAL", Veiculos: v("ida")},
		{Letreiro: "1701-21", Codigo: 101, Sentido: 2, TerminalPrincipal: "METRÔ TUCURUVI", TerminalSecundario: "JOVA RURAL", Veiculos: v("volta")},
		{Letreiro: "709G-10", Codigo: 200, Sentido: 2, TerminalPrincipal: "ITAIM BIBI", TerminalSecundario: "TERM. GUARAPIRANGA", Veiculos: v("circular")},
		{Letreiro: "8000-10", Codigo: 300, Sentido: 1, TerminalPrincipal: "PÇA. RAMOS", TerminalSecundario: "TERM. LAPA", Veiculos: v("outra")},
	}}
}

func prefixosDaRota(t *testing.T, s *Servidor, trechos ...string) (int, []string) {
	t.Helper()
	q := url.Values{"trecho": trechos}
	resp, b := pedir(t, s, "/api/posicoes?"+q.Encode(), false)
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, nil
	}
	var c corpoPosicoes
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	var ps []string
	for _, v := range c.Veiculos {
		ps = append(ps, v[0].(string))
	}
	sort.Strings(ps)
	if c.Cidade != 4 {
		t.Errorf("total_cidade %d, queria 4 (a cidade toda, não só a rota)", c.Cidade)
	}
	return resp.StatusCode, ps
}

func TestPosicoesSoDaRota(t *testing.T) {
	s := novoServidor(t)
	s.Atualizar(posicoesDeRota(), time.Date(2026, 12, 15, 21, 0, 10, 0, time.UTC))

	casos := []struct {
		trechos []string
		quer    string
	}{
		// Só o sentido da rota: o destino do GTFS é um dos terminais da SPTrans.
		{[]string{"1701-21|Metrô Tucuruvi"}, "ida"},
		{[]string{"1701-21|metro tucuruvi"}, "ida"},
		{[]string{"1701-21|Jova Rural"}, "volta"},
		// Destino que não é terminal (linha circular, nome diferente): a linha toda.
		{[]string{"1701-21|Metrô Tucuruvi", "709G-10|Santo Amaro"}, "circular ida"},
		// Sem rota escolhida: nenhum ônibus.
		{[]string{""}, ""},
		{[]string{"9999-10|Lugar Nenhum"}, ""},
	}
	for _, k := range casos {
		status, ps := prefixosDaRota(t, s, k.trechos...)
		if status != http.StatusOK || strings.Join(ps, " ") != k.quer {
			t.Errorf("trechos %q: status %d, ônibus %q, queria %q", k.trechos, status, ps, k.quer)
		}
	}
}

func TestPosicoesTrechoInvalido(t *testing.T) {
	s := novoServidor(t)
	s.Atualizar(posicoesDeRota(), time.Date(2026, 12, 15, 21, 0, 10, 0, time.UTC))
	muitos := make([]string, 9)
	for i := range muitos {
		muitos[i] = "8000-10|Term. Lapa"
	}
	for _, ts := range [][]string{{"8000-10"}, muitos} {
		if status, _ := prefixosDaRota(t, s, ts...); status != http.StatusBadRequest {
			t.Errorf("trechos %q: status %d, queria 400", ts, status)
		}
	}
}
