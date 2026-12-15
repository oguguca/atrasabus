package rota

import (
	"math"
	"time"

	"github.com/oguguca/atrasabus/internal/gtfs"
)

// Opcao é uma forma de fazer a viagem.
type Opcao struct {
	Saida      time.Time `json:"saida"`
	Chegada    time.Time `json:"chegada"`
	Minutos    int       `json:"minutos"`
	Conducoes  int       `json:"conducoes"` // ônibus/metrô/trem usados
	CaminhadaM int       `json:"caminhada_m"`
	Trechos    []Trecho  `json:"trechos"`
}

// Trecho é uma parte da viagem: a pé ou numa condução.
type Trecho struct {
	Modo    string       `json:"modo"` // a_pe, onibus, metro, trem, outro
	De      Local        `json:"de"`
	Para    Local        `json:"para"`
	Saida   time.Time    `json:"saida"`
	Chegada time.Time    `json:"chegada"`
	Metros  int          `json:"metros,omitempty"`  // a pé
	Linha   *InfoLinha   `json:"linha,omitempty"`   // condução
	Paradas int          `json:"paradas,omitempty"` // quantas paradas até descer
	Desenho [][2]float64 `json:"desenho"`           // [lon, lat], para o mapa
}

// Local é uma ponta de trecho.
type Local struct {
	Nome     string  `json:"nome"`
	ParadaID string  `json:"parada_id,omitempty"`
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
}

// InfoLinha descreve a condução de um trecho.
type InfoLinha struct {
	Codigo   string `json:"codigo"`
	Nome     string `json:"nome"`
	Destino  string `json:"destino"`
	Cor      string `json:"cor,omitempty"`
	CorTexto string `json:"cor_texto,omitempty"`
}

func (p *Planejador) local(par int) Local {
	x := p.feed.Paradas[par]
	return Local{Nome: x.Nome, ParadaID: x.ID, Lat: x.Lat, Lon: x.Lon}
}

func pontoLocal(nome string, c Coordenada) Local {
	return Local{Nome: nome, Lat: c.Lat, Lon: c.Lon}
}

func (p *Planejador) soAPe(origem, destino Coordenada, metros float64, momento time.Time) Opcao {
	seg := aPe(metros)
	t := Trecho{
		Modo: "a_pe", De: pontoLocal("Você", origem), Para: pontoLocal("Destino", destino),
		Saida: momento, Chegada: momento.Add(time.Duration(seg) * time.Second), Metros: int(metros),
		Desenho: [][2]float64{{origem.Lon, origem.Lat}, {destino.Lon, destino.Lat}},
	}
	return Opcao{Saida: momento, Chegada: t.Chegada, Minutos: minutos(seg), CaminhadaM: int(metros), Trechos: []Trecho{t}}
}

func minutos(seg int32) int { return int(math.Ceil(float64(seg) / 60)) }

// montar refaz o caminho de trás para frente a partir dos rótulos.
func (p *Planejador) montar(k, ultima int, fim int32, chegada [][]int32, rotulos [][]rotulo,
	saida vizinho, origem, destino Coordenada, dia time.Time, t0 int32) Opcao {

	hora := func(s int32) time.Time { return dia.Add(time.Duration(s) * time.Second) }
	var trechos []Trecho

	ultimaLocal := p.local(ultima)
	trechos = append(trechos, Trecho{
		Modo: "a_pe", De: ultimaLocal, Para: pontoLocal("Destino", destino),
		Saida: hora(chegada[k][ultima]), Chegada: hora(fim), Metros: int(saida.metros),
		Desenho: [][2]float64{{ultimaLocal.Lon, ultimaLocal.Lat}, {destino.Lon, destino.Lat}},
	})

	atual, rodada := ultima, k
	for {
		r := rotulos[rodada][atual]
		switch r.tipo {
		case porBaldeacao:
			de := int(r.de)
			a, b := p.local(de), p.local(atual)
			trechos = append(trechos, Trecho{
				Modo: "a_pe", De: a, Para: b,
				Saida: hora(chegada[rodada][de]), Chegada: hora(chegada[rodada][atual]), Metros: int(r.metros),
				Desenho: [][2]float64{{a.Lon, a.Lat}, {b.Lon, b.Lat}},
			})
			atual = de
		case porConducao:
			pad := &p.feed.Padroes[r.padrao]
			l := p.feed.Linhas[pad.Linha]
			emb, des := int(r.embarque), int(r.desembarq)
			codigo := l.Curto
			if codigo == "" {
				codigo = l.ID
			}
			trechos = append(trechos, Trecho{
				Modo: l.Modo(), De: p.local(pad.Paradas[emb]), Para: p.local(pad.Paradas[des]),
				Saida: hora(r.inicio + pad.Partida[emb]), Chegada: hora(r.inicio + pad.Chegada[des]),
				Linha:   &InfoLinha{Codigo: codigo, Nome: l.Longo, Destino: pad.Destino, Cor: l.Cor, CorTexto: l.CorTexto},
				Paradas: des - emb,
				Desenho: p.desenho(pad, emb, des),
			})
			atual = pad.Paradas[emb]
			rodada--
		case porAcesso:
			b := p.local(atual)
			trechos = append(trechos, Trecho{
				Modo: "a_pe", De: pontoLocal("Você", origem), Para: b,
				Saida: hora(t0), Chegada: hora(chegada[0][atual]), Metros: int(r.metros),
				Desenho: [][2]float64{{origem.Lon, origem.Lat}, {b.Lon, b.Lat}},
			})
			return fechar(trechos, k, hora(t0), hora(fim), fim-t0)
		default:
			// Não acontece: todo rótulo alcançado tem origem. Devolve o que deu.
			return fechar(trechos, k, hora(t0), hora(fim), fim-t0)
		}
	}
}

// fechar põe os trechos na ordem, junta caminhadas seguidas e soma.
func fechar(invertidos []Trecho, k int, saida, chegada time.Time, seg int32) Opcao {
	var ts []Trecho
	for i := len(invertidos) - 1; i >= 0; i-- {
		t := invertidos[i]
		if t.Modo == "a_pe" && t.Metros < 5 {
			continue // já está na parada (ou desce e sobe no mesmo lugar)
		}
		if n := len(ts); n > 0 && t.Modo == "a_pe" && ts[n-1].Modo == "a_pe" {
			ts[n-1].Para = t.Para
			ts[n-1].Chegada = t.Chegada
			ts[n-1].Metros += t.Metros
			ts[n-1].Desenho = append(ts[n-1].Desenho, t.Desenho[1:]...)
			continue
		}
		ts = append(ts, t)
	}
	op := Opcao{Saida: saida, Chegada: chegada, Minutos: minutos(seg), Conducoes: k, Trechos: ts}
	for _, t := range ts {
		op.CaminhadaM += t.Metros
	}
	return op
}

// desenho devolve o trecho do trajeto oficial (shapes.txt) entre as duas
// paradas. Sem trajeto, liga as paradas do caminho em linha reta.
func (p *Planejador) desenho(pad *gtfs.Padrao, emb, des int) [][2]float64 {
	a := p.feed.Paradas[pad.Paradas[emb]]
	b := p.feed.Paradas[pad.Paradas[des]]
	if pts := p.feed.Formas[pad.Forma]; len(pts) > 1 {
		ia := maisPerto(pts, a.Lat, a.Lon, 0)
		ib := maisPerto(pts, b.Lat, b.Lon, ia)
		if ib > ia {
			res := make([][2]float64, 0, ib-ia+1)
			for _, pt := range pts[ia : ib+1] {
				res = append(res, [2]float64{float64(pt.Lon), float64(pt.Lat)})
			}
			return res
		}
	}
	res := make([][2]float64, 0, des-emb+1)
	for _, par := range pad.Paradas[emb : des+1] {
		x := p.feed.Paradas[par]
		res = append(res, [2]float64{x.Lon, x.Lat})
	}
	return res
}

func maisPerto(pts []gtfs.Ponto, lat, lon float64, desde int) int {
	melhor, dist := desde, math.Inf(1)
	for i := desde; i < len(pts); i++ {
		d := Metros(lat, lon, float64(pts[i].Lat), float64(pts[i].Lon))
		if d < dist {
			melhor, dist = i, d
		}
	}
	return melhor
}
