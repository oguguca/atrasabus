// Package rota calcula como ir de um ponto a outro de ônibus, metrô e trem
// usando só o GTFS: linhas, paradas e horários oficiais. Nada é inventado:
// se o GTFS não tem uma ligação, ela não aparece.
//
// O algoritmo é o RAPTOR (Delling, Pajor e Werneck, 2012): em cada rodada
// ele pega mais um veículo e descobre o horário mais cedo em que dá para
// chegar a cada parada. A rodada k responde "chegando com k conduções".
// Assim saem, de graça, as opções com menos baldeações e as mais rápidas.
package rota

import (
	"errors"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // fuso de São Paulo mesmo em Windows sem base de fusos

	"github.com/oguguca/atrasabus/internal/gtfs"
)

// Parâmetros da caminhada e da busca.
const (
	velocidadePe    = 1.2  // m/s, passo tranquilo
	fatorDesvio     = 1.3  // a rua não é linha reta
	raioAcesso      = 1000 // m: paradas consideradas perto da origem e do destino
	raioBaldeacao   = 400  // m: a pé entre duas paradas numa baldeação
	tempoBaldeacao  = 60   // s: folga mínima para trocar de condução
	maximoConducoes = 4    // ônibus/metrô/trem numa viagem
	esperaMaxima    = 90 * 60
	caminhadaDireta = 2500   // m: até aqui, oferece ir só a pé
	ganhoMinimo     = 5 * 60 // s: uma condução a mais só se chegar isso antes
	maxAlternativas = 2      // caminhos com outras linhas, além dos mais rápidos
	maxProibidas    = 4      // linhas da rota mais rápida tiradas, uma por vez
	tamanhoCelula   = 0.005
	infinito        = int32(math.MaxInt32)
)

var fusoSP = func() *time.Location {
	l, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		return time.FixedZone("BRT", -3*3600)
	}
	return l
}()

// ErrForaDaArea indica origem ou destino sem nenhuma parada por perto.
var ErrForaDaArea = errors.New("rota: nenhuma parada perto da origem ou do destino")

// Coordenada em graus.
type Coordenada struct{ Lat, Lon float64 }

type vizinho struct {
	parada   int
	segundos int32
	metros   int32
}

type noPadrao struct {
	padrao, indice int
}

type celula struct{ x, y int32 }

// Planejador responde rotas sobre um GTFS carregado. É seguro para uso
// concorrente.
type Planejador struct {
	feed        *gtfs.Feed
	grade       map[celula][]int
	baldeacoes  [][]vizinho
	padroesEm   [][]noPadrao
	maiorTrecho []int32 // por padrão: última chegada relativa (para viagens da véspera)

	mu       sync.Mutex
	diaCache string
	saidas   [][]int32 // por padrão: inícios do dia, em segundos (pode ser negativo: véspera)
}

// Novo prepara o planejador: grade espacial, baldeações a pé e índices.
func Novo(f *gtfs.Feed) *Planejador {
	p := &Planejador{
		feed:        f,
		grade:       make(map[celula][]int),
		padroesEm:   make([][]noPadrao, len(f.Paradas)),
		maiorTrecho: make([]int32, len(f.Padroes)),
	}
	for i, par := range f.Paradas {
		c := celulaDe(par.Lat, par.Lon)
		p.grade[c] = append(p.grade[c], i)
	}
	for pi, pad := range f.Padroes {
		for i, par := range pad.Paradas {
			p.padroesEm[par] = append(p.padroesEm[par], noPadrao{pi, i})
		}
		p.maiorTrecho[pi] = pad.Chegada[len(pad.Chegada)-1]
	}
	p.baldeacoes = make([][]vizinho, len(f.Paradas))
	for i, par := range f.Paradas {
		for _, v := range p.perto(par.Lat, par.Lon, raioBaldeacao) {
			if v.parada != i {
				p.baldeacoes[i] = append(p.baldeacoes[i], v)
			}
		}
	}
	return p
}

func celulaDe(lat, lon float64) celula {
	return celula{int32(math.Floor(lat / tamanhoCelula)), int32(math.Floor(lon / tamanhoCelula))}
}

// perto devolve as paradas a até raio metros, com o tempo a pé.
func (p *Planejador) perto(lat, lon float64, raio float64) []vizinho {
	c := celulaDe(lat, lon)
	alcance := int32(math.Ceil(raio/(tamanhoCelula*111320*math.Cos(lat*math.Pi/180)))) + 1
	var res []vizinho
	for dx := -alcance; dx <= alcance; dx++ {
		for dy := -alcance; dy <= alcance; dy++ {
			for _, i := range p.grade[celula{c.x + dx, c.y + dy}] {
				par := p.feed.Paradas[i]
				d := Metros(lat, lon, par.Lat, par.Lon)
				if d <= raio {
					res = append(res, vizinho{parada: i, segundos: aPe(d), metros: int32(d)})
				}
			}
		}
	}
	return res
}

func aPe(metros float64) int32 {
	return int32(math.Ceil(metros * fatorDesvio / velocidadePe))
}

// saidasDoDia devolve, por padrão, os inícios das viagens que rodam no dia,
// incluindo as da véspera que ainda estão rodando depois da meia-noite.
func (p *Planejador) saidasDoDia(dia time.Time) [][]int32 {
	chave := dia.Format("20060102")
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.diaCache == chave {
		return p.saidas
	}
	hoje := p.feed.ServicosAtivos(dia)
	ontem := p.feed.ServicosAtivos(dia.AddDate(0, 0, -1))
	saidas := make([][]int32, len(p.feed.Padroes))
	for pi, pad := range p.feed.Padroes {
		var lista []int32
		for _, s := range pad.Saidas {
			if ontem[s.Servico] && s.Inicio-86400+p.maiorTrecho[pi] >= 0 {
				lista = append(lista, s.Inicio-86400)
			}
		}
		for _, s := range pad.Saidas {
			if hoje[s.Servico] {
				lista = append(lista, s.Inicio)
			}
		}
		sort.Slice(lista, func(a, b int) bool { return lista[a] < lista[b] })
		saidas[pi] = lista
	}
	p.diaCache, p.saidas = chave, saidas
	return saidas
}

// rotulo guarda como se chegou a uma parada numa rodada.
type rotulo struct {
	tipo      uint8 // 0 nada, 1 acesso a pé, 2 condução, 3 baldeação a pé
	padrao    int32
	embarque  int32 // índice no padrão onde embarcou
	desembarq int32 // índice no padrão onde desceu
	inicio    int32 // início da viagem (segundos do dia)
	de        int32 // parada de onde veio a pé (baldeação)
	metros    int32 // caminhada
}

const (
	semRotulo uint8 = iota
	porAcesso
	porConducao
	porBaldeacao
)

// Planejar calcula as opções para sair agora (momento) de origem a destino:
// as mais rápidas para cada número de conduções e, além delas, caminhos por
// outras linhas que chegam pouco depois. Quem conhece a cidade às vezes
// prefere o caminho de sempre (o metrô direto em vez de trocar para o trem),
// e só a mais rápida escondia essa opção.
func (p *Planejador) Planejar(origem, destino Coordenada, momento time.Time) ([]Opcao, error) {
	opcoes, err := p.calcular(origem, destino, momento, nil)
	if err != nil || len(opcoes) == 0 {
		return opcoes, err
	}
	return p.comAlternativas(origem, destino, momento, opcoes), nil
}

// comAlternativas calcula de novo sem cada linha da rota mais rápida (uma
// por vez) e acrescenta até maxAlternativas caminhos novos que:
//   - usam outra combinação de linhas;
//   - não têm mais conduções que as opções que já existem;
//   - não demoram mais que 1,5 vez a mais rápida + 10 min (a mesma regra de
//     enxugar).
func (p *Planejador) comAlternativas(origem, destino Coordenada, momento time.Time, opcoes []Opcao) []Opcao {
	vistas := make(map[string]bool)
	maisConducoes := 0
	for _, op := range opcoes {
		vistas[linhasUsadas(op)] = true
		maisConducoes = max(maisConducoes, op.Conducoes)
	}
	// A mais rápida de verdade (ir a pé não conta: não tem linha para tirar).
	var rapida *Opcao
	for i := range opcoes {
		if opcoes[i].Conducoes > 0 && (rapida == nil || opcoes[i].Chegada.Before(rapida.Chegada)) {
			rapida = &opcoes[i]
		}
	}
	if rapida == nil {
		return opcoes
	}
	maxMinutos := rapida.Minutos*3/2 + 10

	var proibir []string
	for _, t := range rapida.Trechos {
		if t.Linha != nil && len(proibir) < maxProibidas {
			proibir = append(proibir, t.Linha.Codigo)
		}
	}
	var alternativas []Opcao
	for _, codigo := range proibir {
		outras, err := p.calcular(origem, destino, momento, map[string]bool{codigo: true})
		if err != nil {
			continue
		}
		for _, op := range outras {
			chave := linhasUsadas(op)
			if op.Conducoes == 0 || op.Conducoes > maisConducoes || op.Minutos > maxMinutos || vistas[chave] {
				continue
			}
			vistas[chave] = true
			alternativas = append(alternativas, op)
		}
	}
	sort.SliceStable(alternativas, func(i, j int) bool { return alternativas[i].Chegada.Before(alternativas[j].Chegada) })
	if len(alternativas) > maxAlternativas {
		alternativas = alternativas[:maxAlternativas]
	}
	opcoes = append(opcoes, alternativas...)
	sort.SliceStable(opcoes, func(i, j int) bool { return opcoes[i].Chegada.Before(opcoes[j].Chegada) })
	return opcoes
}

// linhasUsadas identifica uma opção pela sequência de linhas ("8000-10>L1").
func linhasUsadas(op Opcao) string {
	var b strings.Builder
	for _, t := range op.Trechos {
		if t.Linha != nil {
			b.WriteString(t.Linha.Codigo)
			b.WriteByte('>')
		}
	}
	return b.String()
}

// codigoLinha é o código mostrado para a linha: o nome curto ou o ID.
func codigoLinha(l gtfs.Linha) string {
	if l.Curto != "" {
		return l.Curto
	}
	return l.ID
}

// calcular roda o RAPTOR. As linhas em proibidas (pelo código) não são usadas.
func (p *Planejador) calcular(origem, destino Coordenada, momento time.Time, proibidas map[string]bool) ([]Opcao, error) {
	momento = momento.In(fusoSP)
	dia := time.Date(momento.Year(), momento.Month(), momento.Day(), 0, 0, 0, 0, fusoSP)
	t0 := int32(momento.Sub(dia).Seconds())
	saidas := p.saidasDoDia(dia)

	acesso := p.perto(origem.Lat, origem.Lon, raioAcesso)
	saida := p.perto(destino.Lat, destino.Lon, raioAcesso)
	direto := Metros(origem.Lat, origem.Lon, destino.Lat, destino.Lon)

	var opcoes []Opcao
	if direto <= caminhadaDireta {
		opcoes = append(opcoes, p.soAPe(origem, destino, direto, momento))
	}
	if len(acesso) == 0 || len(saida) == 0 {
		if len(opcoes) > 0 {
			return opcoes, nil
		}
		return nil, ErrForaDaArea
	}

	n := len(p.feed.Paradas)
	chegada := make([][]int32, maximoConducoes+1)
	rotulos := make([][]rotulo, maximoConducoes+1)
	melhor := make([]int32, n)
	for i := range melhor {
		melhor[i] = infinito
	}
	for k := range chegada {
		chegada[k] = make([]int32, n)
		rotulos[k] = make([]rotulo, n)
		for i := range chegada[k] {
			chegada[k][i] = infinito
		}
	}

	marcadas := make(map[int]bool)
	for _, a := range acesso {
		t := t0 + a.segundos
		if t < chegada[0][a.parada] {
			chegada[0][a.parada] = t
			melhor[a.parada] = t
			rotulos[0][a.parada] = rotulo{tipo: porAcesso, metros: a.metros}
			marcadas[a.parada] = true
		}
	}
	saidaPorParada := make(map[int]vizinho, len(saida))
	for _, s := range saida {
		saidaPorParada[s.parada] = s
	}

	melhorDestino := infinito
	type fim struct {
		parada  int
		chegada int32
	}
	fins := make([]fim, maximoConducoes+1)
	for k := range fins {
		fins[k] = fim{parada: -1, chegada: infinito}
	}

	for k := 1; k <= maximoConducoes && len(marcadas) > 0; k++ {
		// Pronto para embarcar: chegada da rodada anterior (+ folga de troca).
		pronto := func(par int) int32 {
			t := chegada[k-1][par]
			if t == infinito {
				return infinito
			}
			if k > 1 {
				t += tempoBaldeacao
			}
			return t
		}

		fila := make(map[int]int)
		for par := range marcadas {
			for _, np := range p.padroesEm[par] {
				if proibidas != nil && proibidas[codigoLinha(p.feed.Linhas[p.feed.Padroes[np.padrao].Linha])] {
					continue
				}
				if i, ok := fila[np.padrao]; !ok || np.indice < i {
					fila[np.padrao] = np.indice
				}
			}
		}
		marcadas = make(map[int]bool)

		for pi, inicioIdx := range fila {
			pad := &p.feed.Padroes[pi]
			lista := saidas[pi]
			viagem := infinito
			embarque := -1
			for i := inicioIdx; i < len(pad.Paradas); i++ {
				par := pad.Paradas[i]
				if viagem != infinito {
					t := viagem + pad.Chegada[i]
					if t < melhor[par] && t < melhorDestino {
						chegada[k][par] = t
						melhor[par] = t
						rotulos[k][par] = rotulo{tipo: porConducao, padrao: int32(pi), embarque: int32(embarque), desembarq: int32(i), inicio: viagem}
						marcadas[par] = true
					}
				}
				r := pronto(par)
				if r == infinito || (viagem != infinito && r > viagem+pad.Partida[i]) {
					continue
				}
				// Primeira viagem que passa aqui depois de r.
				j := sort.Search(len(lista), func(x int) bool { return lista[x]+pad.Partida[i] >= r })
				if j < len(lista) && lista[j]+pad.Partida[i]-r <= esperaMaxima && (viagem == infinito || lista[j] < viagem) {
					viagem = lista[j]
					embarque = i
				}
			}
		}

		// Baldeação a pé a partir de quem chegou de condução nesta rodada.
		// Guarda os horários antes: uma parada alcançada a pé nesta rodada não
		// serve de ponto de partida para outra caminhada.
		type desceu struct {
			parada int
			t      int32
		}
		deConducao := make([]desceu, 0, len(marcadas))
		for par := range marcadas {
			deConducao = append(deConducao, desceu{par, chegada[k][par]})
		}
		for _, d := range deConducao {
			par := d.parada
			for _, v := range p.baldeacoes[par] {
				t := d.t + v.segundos
				if t < melhor[v.parada] && t < melhorDestino {
					chegada[k][v.parada] = t
					melhor[v.parada] = t
					rotulos[k][v.parada] = rotulo{tipo: porBaldeacao, de: int32(par), metros: v.metros}
					marcadas[v.parada] = true
				}
			}
		}

		// Melhor chegada ao destino com k conduções.
		for par, s := range saidaPorParada {
			if chegada[k][par] == infinito {
				continue
			}
			if t := chegada[k][par] + s.segundos; t < fins[k].chegada {
				fins[k] = fim{parada: par, chegada: t}
			}
		}
		if fins[k].chegada < melhorDestino {
			melhorDestino = fins[k].chegada
		}
	}

	// Fica com as opções em que mais conduções compensam: cada uma tem que
	// chegar antes de todas as que usam menos conduções (ir a pé conta como
	// zero conduções).
	ate := infinito
	if direto <= caminhadaDireta {
		ate = t0 + aPe(direto)
	}
	for k := 1; k <= maximoConducoes; k++ {
		f := fins[k]
		if f.parada < 0 || f.chegada == infinito || f.chegada >= ate {
			continue
		}
		ate = f.chegada
		op := p.montar(k, f.parada, f.chegada, chegada, rotulos, saidaPorParada[f.parada], origem, destino, dia, t0)
		opcoes = append(opcoes, op)
	}
	opcoes = enxugar(opcoes)
	sort.SliceStable(opcoes, func(i, j int) bool { return opcoes[i].Chegada.Before(opcoes[j].Chegada) })
	return opcoes, nil
}

// enxugar tira as opções que ninguém escolheria:
//   - com mais conduções, mas chegando menos de ganhoMinimo antes de uma
//     opção com menos conduções (pegar um ônibus por 2 paradas para ganhar
//     1 minuto no papel não vale: a espera real varia mais que isso);
//   - muito mais lentas que a mais rápida (mais de 1,5 vez o tempo dela
//     mais 10 minutos). Ir só a pé fica sempre, porque não depende de horário.
func enxugar(opcoes []Opcao) []Opcao {
	porConducoes := append([]Opcao(nil), opcoes...)
	sort.SliceStable(porConducoes, func(i, j int) bool { return porConducoes[i].Conducoes < porConducoes[j].Conducoes })
	var valem []Opcao
	for _, op := range porConducoes {
		compensa := true
		for _, menos := range valem {
			if menos.Conducoes < op.Conducoes && op.Chegada.After(menos.Chegada.Add(-ganhoMinimo*time.Second)) {
				compensa = false
				break
			}
		}
		if compensa {
			valem = append(valem, op)
		}
	}
	maisRapida := math.MaxInt
	for _, op := range valem {
		maisRapida = min(maisRapida, op.Minutos)
	}
	var fica []Opcao
	for _, op := range valem {
		if op.Conducoes == 0 || op.Minutos <= maisRapida*3/2+10 {
			fica = append(fica, op)
		}
	}
	return fica
}

// Metros entre dois pontos (haversine).
func Metros(lat1, lon1, lat2, lon2 float64) float64 {
	const raio = 6371000.0
	rad := math.Pi / 180
	dLat := (lat2 - lat1) * rad
	dLon := (lon2 - lon1) * rad
	h := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * raio * math.Asin(math.Sqrt(h))
}
