package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/oguguca/atrasabus/internal/olhovivo"
)

const (
	// ladoMaximoGTFS limita /api/paradas a uns 10 km de lado quando as paradas
	// vêm do GTFS.
	ladoMaximoGTFS = 0.1
	// ladoMaximoBBox é o limite sem GTFS, uns 5 km de lado: cada linha da
	// área vira uma chamada à SPTrans (na primeira vez; depois fica guardada).
	ladoMaximoBBox = 0.05
	// folgaLinhas: além dos ônibus dentro da área, também conta as linhas dos
	// ônibus até ~1 km fora dela, que provavelmente passam por ali.
	folgaLinhas = 0.01
	// maximoLinhas por pedido, para a primeira consulta de uma área não
	// disparar centenas de chamadas.
	maximoLinhas = 120
	// buscasSimultaneas à SPTrans por pedido.
	buscasSimultaneas = 8
	// tempoParadas: depois disso, /api/paradas responde com o que já tem e
	// marca "completo": false. O resto continua chegando no cache.
	tempoParadas = 8 * time.Second
)

type linhaDaParada struct {
	ID       int    `json:"id,omitempty"` // código da SPTrans; não existe no GTFS
	Letreiro string `json:"letreiro"`
	Destino  string `json:"destino"`
}

type paradaResposta struct {
	Codigo   int             `json:"codigo"`
	Nome     string          `json:"nome"`
	Endereco string          `json:"endereco"`
	Lat      float64         `json:"lat"`
	Lon      float64         `json:"lon"`
	Linhas   []linhaDaParada `json:"linhas"`
}

// GET /api/paradas?bbox=oeste,sul,leste,norte
//
// Com o GTFS carregado, são todas as paradas de ônibus da área. Sem ele, o
// que dá para saber pela SPTrans, que não tem busca por lugar: pega as linhas que têm
// ônibus na área agora, pede as paradas de cada uma e devolve as que caem
// dentro da área (ela não informa todas).
func (s *Servidor) rotaParadas(w http.ResponseWriter, r *http.Request) {
	caixa, err := lerBBox(r.URL.Query().Get("bbox"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	m := s.malha.Load()
	lado := ladoMaximoBBox
	if m != nil {
		lado = ladoMaximoGTFS
	}
	if caixa.leste-caixa.oeste > lado || caixa.norte-caixa.sul > lado {
		http.Error(w, "área grande demais: chegue mais perto no mapa", http.StatusBadRequest)
		return
	}
	if m != nil {
		responderJSON(w, r, http.StatusOK, map[string]any{"completo": true, "fonte": "gtfs", "paradas": m.naArea(caixa)})
		return
	}
	e := s.atual.Load()
	if e == nil {
		http.Error(w, "ainda não há coleta: tente de novo em alguns segundos", http.StatusServiceUnavailable)
		return
	}

	ids := linhasPerto(e, caixa)
	ctx, cancel := context.WithTimeout(r.Context(), tempoParadas)
	defer cancel()

	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		vagas    = make(chan struct{}, buscasSimultaneas)
		porCod   = make(map[int]*paradaResposta)
		completo = true
	)
	for _, id := range ids {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			select {
			case vagas <- struct{}{}:
				defer func() { <-vagas }()
			case <-ctx.Done():
				mu.Lock()
				completo = false
				mu.Unlock()
				return
			}
			ps, err := s.paradas.pegar(ctx, id, func(c context.Context) ([]olhovivo.Parada, error) {
				return s.fonte.ParadasPorLinha(c, id)
			})
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				completo = false
				if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
					s.log.Warn("paradas da linha", "id_linha", id, "erro", err)
				}
				return
			}
			info := e.linhas[id]
			for _, p := range ps {
				if !caixa.contem(p.Lon, p.Lat) {
					continue
				}
				pr, ok := porCod[p.Codigo]
				if !ok {
					pr = &paradaResposta{
						Codigo: p.Codigo, Nome: strings.TrimSpace(p.Nome),
						Endereco: strings.TrimSpace(p.Endereco), Lat: p.Lat, Lon: p.Lon,
					}
					porCod[p.Codigo] = pr
				}
				pr.Linhas = append(pr.Linhas, linhaDaParada{ID: id, Letreiro: info.letreiro, Destino: info.destino})
			}
		}(id)
	}
	wg.Wait()

	lista := make([]paradaResposta, 0, len(porCod))
	for _, p := range porCod {
		sort.Slice(p.Linhas, func(i, j int) bool { return p.Linhas[i].Letreiro < p.Linhas[j].Letreiro })
		lista = append(lista, *p)
	}
	sort.Slice(lista, func(i, j int) bool { return lista[i].Codigo < lista[j].Codigo })

	w.Header().Set("Cache-Control", "no-store")
	corpo, _ := json.Marshal(map[string]any{"completo": completo, "fonte": "sptrans", "paradas": lista})
	escreverJSON(w, r, corpo)
}

// linhasPerto devolve os códigos das linhas com ônibus dentro da área ou logo
// ao redor, das mais presentes para as menos.
func linhasPerto(e *estado, caixa bbox) []int {
	larga := bbox{
		oeste: caixa.oeste - folgaLinhas, sul: caixa.sul - folgaLinhas,
		leste: caixa.leste + folgaLinhas, norte: caixa.norte + folgaLinhas,
	}
	conta := make(map[int]int)
	for _, v := range e.veiculos {
		if larga.contem(v.lon, v.lat) {
			conta[v.idLinha]++
		}
	}
	ids := make([]int, 0, len(conta))
	for id := range conta {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		if conta[ids[i]] != conta[ids[j]] {
			return conta[ids[i]] > conta[ids[j]]
		}
		return ids[i] < ids[j]
	})
	if len(ids) > maximoLinhas {
		ids = ids[:maximoLinhas]
	}
	return ids
}

type onibusPrevisto struct {
	Prefixo   string  `json:"prefixo"`
	Chegada   string  `json:"chegada"` // "HH:MM", horário de SP
	Minutos   int     `json:"minutos"` // a partir da hora da previsão
	Acessivel bool    `json:"acessivel"`
	Lat       float64 `json:"lat"`
	Lon       float64 `json:"lon"`
}

type linhaPrevista struct {
	Letreiro string           `json:"letreiro"`
	ID       int              `json:"id"`
	Sentido  int              `json:"sentido"`
	Destino  string           `json:"destino"`
	Onibus   []onibusPrevisto `json:"onibus"`
}

// GET /api/previsao?parada=codigo: a previsão de chegada que a SPTrans dá
// para a parada, com os minutos já calculados.
func (s *Servidor) rotaPrevisao(w http.ResponseWriter, r *http.Request) {
	codigo, err := strconv.Atoi(r.URL.Query().Get("parada"))
	if err != nil || codigo <= 0 {
		http.Error(w, "parada deve ser o código numérico da parada", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	corpo, err := s.previsoes.pegar(ctx, codigo, func(c context.Context) ([]byte, error) {
		p, err := s.fonte.PrevisaoParada(c, codigo)
		if err != nil {
			return nil, err
		}
		return json.Marshal(montarPrevisao(codigo, p))
	})
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			http.Error(w, "a SPTrans demorou para responder", http.StatusGatewayTimeout)
			return
		}
		s.log.Warn("previsão da parada", "parada", codigo, "erro", err)
		http.Error(w, "a SPTrans não respondeu a previsão", http.StatusBadGateway)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	escreverJSON(w, r, corpo)
}

func montarPrevisao(codigo int, p *olhovivo.Previsao) map[string]any {
	linhas := []linhaPrevista{}
	if p.Parada != nil {
		for _, l := range p.Parada.Linhas {
			lp := linhaPrevista{Letreiro: l.Letreiro, ID: l.Codigo, Sentido: l.Sentido, Destino: l.Destino()}
			for _, v := range l.Veiculos {
				min, ok := minutosEntre(p.Hora, v.Chegada)
				if !ok {
					continue
				}
				lp.Onibus = append(lp.Onibus, onibusPrevisto{
					Prefixo: string(v.Prefixo), Chegada: v.Chegada, Minutos: min,
					Acessivel: v.Acessivel, Lat: v.Lat, Lon: v.Lon,
				})
			}
			if len(lp.Onibus) == 0 {
				continue
			}
			sort.Slice(lp.Onibus, func(i, j int) bool { return lp.Onibus[i].Minutos < lp.Onibus[j].Minutos })
			linhas = append(linhas, lp)
		}
	}
	sort.Slice(linhas, func(i, j int) bool { return linhas[i].Onibus[0].Minutos < linhas[j].Onibus[0].Minutos })
	return map[string]any{"parada": codigo, "hora": p.Hora, "linhas": linhas}
}

// minutosEntre("23:58", "00:03") = 5. Chegada que parece ter passado conta 0.
func minutosEntre(de, ate string) (int, bool) {
	a, ok1 := minutoDoDia(de)
	b, ok2 := minutoDoDia(ate)
	if !ok1 || !ok2 {
		return 0, false
	}
	d := (b - a + 1440) % 1440
	if d > 720 { // mais de 12 h "para frente" é, na verdade, um pouco para trás
		d = 0
	}
	return d, true
}

func minutoDoDia(hhmm string) (int, bool) {
	var h, m int
	if _, err := fmt.Sscanf(hhmm, "%d:%d", &h, &m); err != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}
