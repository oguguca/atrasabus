package api

import (
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/oguguca/atrasabus/internal/gtfs"
)

// malha é a parte fixa da rede de ônibus, tirada do GTFS: todas as paradas e
// o trajeto de cada linha. Não muda depois de montada.
type malha struct {
	paradas  []paradaResposta
	trajetos map[string][]trajeto // por letreiro
}

// trajeto é o caminho de uma linha num sentido.
type trajeto struct {
	destino  string
	sentido  int
	desenho  [][2]float64 // [lon, lat]
	paradas  []paradaDoTrajeto
	partidas int // quantas saídas a tabela oficial tem por este caminho
}

type paradaDoTrajeto struct {
	Codigo   int     `json:"codigo"`
	Nome     string  `json:"nome"`
	Endereco string  `json:"endereco"`
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
}

// DefinirMalha liga as paradas e os trajetos oficiais. Antes disso (ou sem
// GTFS), /api/paradas usa as paradas que a SPTrans informa linha a linha.
func (s *Servidor) DefinirMalha(f *gtfs.Feed) { s.malha.Store(novaMalha(f)) }

func novaMalha(f *gtfs.Feed) *malha {
	m := &malha{trajetos: make(map[string][]trajeto)}
	linhasDaParada := make(map[int]map[linhaDaParada]bool)
	for _, pad := range f.Padroes {
		linha := f.Linhas[pad.Linha]
		if linha.Modo() != "onibus" {
			continue // estação de metrô e trem não tem ônibus nem previsão
		}
		t := trajeto{destino: pad.Destino, sentido: pad.Sentido, partidas: len(pad.Saidas)}
		for _, i := range pad.Paradas {
			p, ok := paradaOficial(f.Paradas[i])
			if !ok {
				continue
			}
			t.paradas = append(t.paradas, p)
			if linhasDaParada[i] == nil {
				linhasDaParada[i] = make(map[linhaDaParada]bool)
			}
			linhasDaParada[i][linhaDaParada{Letreiro: linha.Curto, Destino: pad.Destino}] = true
		}
		for _, pt := range f.Formas[pad.Forma] {
			t.desenho = append(t.desenho, [2]float64{grau(pt.Lon), grau(pt.Lat)})
		}
		if len(t.desenho) < 2 { // sem desenho oficial: liga as paradas
			t.desenho = nil
			for _, p := range t.paradas {
				t.desenho = append(t.desenho, [2]float64{p.Lon, p.Lat})
			}
		}
		m.guardar(linha.Curto, t)
	}

	for i, linhas := range linhasDaParada {
		p, _ := paradaOficial(f.Paradas[i])
		pr := paradaResposta{Codigo: p.Codigo, Nome: p.Nome, Endereco: p.Endereco, Lat: p.Lat, Lon: p.Lon}
		for l := range linhas {
			pr.Linhas = append(pr.Linhas, l)
		}
		sort.Slice(pr.Linhas, func(a, b int) bool {
			if pr.Linhas[a].Letreiro != pr.Linhas[b].Letreiro {
				return pr.Linhas[a].Letreiro < pr.Linhas[b].Letreiro
			}
			return pr.Linhas[a].Destino < pr.Linhas[b].Destino
		})
		m.paradas = append(m.paradas, pr)
	}
	sort.Slice(m.paradas, func(a, b int) bool { return m.paradas[a].Codigo < m.paradas[b].Codigo })
	return m
}

// guardar fica com um trajeto por destino: o que tem mais partidas. Os
// outros são variações de poucas viagens (madrugada, desvio de feira).
func (m *malha) guardar(letreiro string, t trajeto) {
	ts := m.trajetos[letreiro]
	for i := range ts {
		if ts[i].sentido == t.sentido && nomeComparavel(ts[i].destino) == nomeComparavel(t.destino) {
			if t.partidas > ts[i].partidas {
				ts[i] = t
			}
			return
		}
	}
	m.trajetos[letreiro] = append(ts, t)
}

// paradaOficial devolve false se o stop_id não é um código do Olho Vivo.
func paradaOficial(p gtfs.Parada) (paradaDoTrajeto, bool) {
	codigo, err := strconv.Atoi(p.ID)
	if err != nil {
		return paradaDoTrajeto{}, false
	}
	return paradaDoTrajeto{
		Codigo: codigo, Nome: strings.TrimSpace(p.Nome), Endereco: strings.TrimSpace(p.Descricao), Lat: p.Lat, Lon: p.Lon,
	}, true
}

// grau passa a coordenada para float64 com 5 casas (~1 m), para o JSON não
// carregar os dígitos que sobram da conversão de float32.
func grau(v float32) float64 {
	g, _ := strconv.ParseFloat(strconv.FormatFloat(float64(v), 'f', 5, 32), 64)
	return g
}

// achar devolve o trajeto da linha para o destino que a SPTrans informa. Se
// o nome não bate, só responde quando a linha tem um trajeto só (circular,
// por exemplo); com dois, escolher seria chutar o sentido.
func (m *malha) achar(letreiro, destino string) (trajeto, bool) {
	ts := m.trajetos[letreiro]
	melhor := -1
	for i, t := range ts {
		if nomeComparavel(t.destino) == nomeComparavel(destino) && (melhor < 0 || t.partidas > ts[melhor].partidas) {
			melhor = i
		}
	}
	if melhor < 0 && len(ts) == 1 {
		melhor = 0
	}
	if melhor < 0 {
		return trajeto{}, false
	}
	return ts[melhor], true
}

func (m *malha) naArea(caixa bbox) []paradaResposta {
	lista := []paradaResposta{}
	for _, p := range m.paradas {
		if caixa.contem(p.Lon, p.Lat) {
			lista = append(lista, p)
		}
	}
	return lista
}

// GET /api/trajeto?linha=letreiro&destino=nome: o caminho oficial da linha
// nesse sentido e as paradas dele, em ordem.
func (s *Servidor) rotaTrajeto(w http.ResponseWriter, r *http.Request) {
	letreiro, destino := r.URL.Query().Get("linha"), r.URL.Query().Get("destino")
	if letreiro == "" || destino == "" {
		erroJSON(w, r, http.StatusBadRequest, "pedido", "Informe linha (letreiro) e destino.")
		return
	}
	m := s.malha.Load()
	if m == nil {
		erroJSON(w, r, http.StatusServiceUnavailable, "sem_gtfs", "Os trajetos oficiais (GTFS) não estão carregados.")
		return
	}
	t, ok := m.achar(letreiro, destino)
	if !ok {
		erroJSON(w, r, http.StatusNotFound, "sem_trajeto", "Não há trajeto oficial para esta linha neste sentido.")
		return
	}
	responderJSON(w, r, http.StatusOK, map[string]any{"desenho": t.desenho, "paradas": t.paradas})
}
