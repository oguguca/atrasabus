package api

import (
	"encoding/json"
	"math"
	"net/http"
	"sort"
	"time"
)

// Critérios para dizer que ônibus estão "andando grudados" (comboio):
//   - mesma linha e mesmo sentido (mesmo código de linha na SPTrans);
//   - a no máximo distanciaComboio um do outro, em linha reta;
//   - posições informadas com no máximo diferencaHorario entre si, para não
//     comparar uma posição nova com uma de minutos atrás;
//   - os dois estão rodando de fato: cada um se deslocou pelo menos
//     deslocamentoMinimo desde uma posição de 2 a 5 minutos atrás. Ônibus no
//     terminal ou na garagem ficam de fora, mesmo quando trocam de baia (uma
//     manobra de ~170 m foi vista nos dados reais);
//   - já estavam perto na posição anterior (de 45 s a 3 min antes). A SPTrans
//     "encaixa" as posições em pontos fixos do trajeto (medido: 73% das
//     posições caem num ponto que outro ônibus também usa), então dois ônibus
//     podem aparecer no mesmo ponto por coincidência. Perto duas vezes seguidas
//     não é coincidência.
const (
	distanciaComboio   = 300.0 // metros
	diferencaHorario   = 60    // segundos
	deslocamentoMinimo = 300.0 // metros
	historicoMinimo    = 120   // segundos: posição de referência mais recente aceita
	historicoMaximo    = 300   // segundos: até onde o histórico vai
	posicaoVelha       = 300   // segundos: ônibus sem posição nova há mais que isso fica de fora
	anteriorMinimo     = 45    // segundos: idade mínima da posição anterior comparada
	anteriorMaximo     = 180   // segundos: idade máxima da posição anterior comparada
)

// tempoParaSaber: histórico mínimo para a lista de comboios valer.
const tempoParaSaber = historicoMaximo * time.Second

// amostra é uma posição informada por um ônibus.
type amostra struct {
	horario  int64
	lat, lon float64
}

// historicoPosicoes guarda, por ônibus, as posições dos últimos minutos.
// Passa de uma coleta para a seguinte.
type historicoPosicoes map[string][]amostra

func acompanharMovimento(anterior historicoPosicoes, vs []veiculo) historicoPosicoes {
	novo := make(historicoPosicoes, len(vs))
	for _, v := range vs {
		velhas := anterior[v.prefixo]
		h := make([]amostra, 0, len(velhas)+1)
		for _, a := range velhas {
			if v.horario-a.horario <= historicoMaximo && a.horario < v.horario {
				h = append(h, a)
			}
		}
		h = append(h, amostra{horario: v.horario, lat: v.lat, lon: v.lon})
		novo[v.prefixo] = h
	}
	return novo
}

// anterior devolve a posição mais recente do ônibus que tenha entre
// anteriorMinimo e anteriorMaximo segundos a menos que a atual.
func anterior(h []amostra, v veiculo) (amostra, bool) {
	for i := len(h) - 1; i >= 0; i-- {
		idade := v.horario - h[i].horario
		if idade >= anteriorMinimo && idade <= anteriorMaximo {
			return h[i], true
		}
		if idade > anteriorMaximo {
			break
		}
	}
	return amostra{}, false
}

// juntosAntes diz se os dois ônibus também estavam perto na posição anterior.
func juntosAntes(hist historicoPosicoes, a, b veiculo) bool {
	pa, ok1 := anterior(hist[a.prefixo], a)
	pb, ok2 := anterior(hist[b.prefixo], b)
	return ok1 && ok2 &&
		abs(pa.horario-pb.horario) <= 2*diferencaHorario &&
		metros(pa.lat, pa.lon, pb.lat, pb.lon) <= distanciaComboio
}

// rodando diz se o ônibus se deslocou o bastante desde uma posição de 2 a 5
// minutos atrás. Sem histórico suficiente, a resposta é não.
func rodando(h []amostra, v veiculo) bool {
	for _, a := range h { // da mais antiga para a mais nova
		if v.horario-a.horario < historicoMinimo {
			break
		}
		if metros(a.lat, a.lon, v.lat, v.lon) >= deslocamentoMinimo {
			return true
		}
	}
	return false
}

type comboio struct {
	Linha     string   `json:"linha"`
	IDLinha   int      `json:"id_linha"`
	Destino   string   `json:"destino"`
	Prefixos  []string `json:"prefixos"`
	Distancia int      `json:"distancia_m"` // maior distância entre dois deles
	Lat       float64  `json:"lat"`         // meio do grupo
	Lon       float64  `json:"lon"`
}

func acharComboios(vs []veiculo, hist historicoPosicoes, coletadoEm time.Time) []comboio {
	agora := coletadoEm.Unix()
	porLinha := make(map[int][]int) // idLinha -> índices em vs
	for i, v := range vs {
		if agora-v.horario <= posicaoVelha && rodando(hist[v.prefixo], v) {
			porLinha[v.idLinha] = append(porLinha[v.idLinha], i)
		}
	}

	var resultado []comboio
	for _, idx := range porLinha {
		if len(idx) < 2 {
			continue
		}
		// Junta em grupos quem está perto de alguém do grupo (union-find).
		pai := make([]int, len(idx))
		for i := range pai {
			pai[i] = i
		}
		var raiz func(int) int
		raiz = func(i int) int {
			for pai[i] != i {
				pai[i] = pai[pai[i]]
				i = pai[i]
			}
			return i
		}
		for a := 0; a < len(idx); a++ {
			for b := a + 1; b < len(idx); b++ {
				va, vb := vs[idx[a]], vs[idx[b]]
				if abs(va.horario-vb.horario) <= diferencaHorario &&
					metros(va.lat, va.lon, vb.lat, vb.lon) <= distanciaComboio &&
					juntosAntes(hist, va, vb) {
					pai[raiz(a)] = raiz(b)
				}
			}
		}
		grupos := make(map[int][]veiculo)
		for i := range idx {
			r := raiz(i)
			grupos[r] = append(grupos[r], vs[idx[i]])
		}
		for _, g := range grupos {
			if len(g) < 2 {
				continue
			}
			resultado = append(resultado, montarComboio(g))
		}
	}

	sort.Slice(resultado, func(i, j int) bool {
		if len(resultado[i].Prefixos) != len(resultado[j].Prefixos) {
			return len(resultado[i].Prefixos) > len(resultado[j].Prefixos)
		}
		if resultado[i].Distancia != resultado[j].Distancia {
			return resultado[i].Distancia < resultado[j].Distancia
		}
		return resultado[i].Linha < resultado[j].Linha
	})
	return resultado
}

func montarComboio(g []veiculo) comboio {
	c := comboio{Linha: g[0].linha, IDLinha: g[0].idLinha, Destino: g[0].destino}
	maior := 0.0
	for i, v := range g {
		c.Prefixos = append(c.Prefixos, v.prefixo)
		c.Lat += v.lat / float64(len(g))
		c.Lon += v.lon / float64(len(g))
		for _, w := range g[i+1:] {
			maior = math.Max(maior, metros(v.lat, v.lon, w.lat, w.lon))
		}
	}
	sort.Strings(c.Prefixos)
	c.Distancia = int(math.Round(maior))
	return c
}

// GET /api/comboios: grupos de ônibus da mesma linha andando grudados agora.
func (s *Servidor) rotaComboios(w http.ResponseWriter, r *http.Request) {
	e := s.atual.Load()
	if e == nil {
		http.Error(w, "ainda não há coleta: tente de novo em alguns segundos", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	lista := e.comboios
	if lista == nil {
		lista = []comboio{}
	}
	corpo, _ := json.Marshal(map[string]any{
		"coletado_em":   e.coletadoEm.Format(time.RFC3339),
		"distancia_max": distanciaComboio,
		// Sem alguns minutos de histórico não dá para saber quem está rodando:
		// "pronto": false quer dizer "ainda não sei", não "não há nenhum".
		"pronto":   e.coletadoEm.Sub(e.observando) >= tempoParaSaber,
		"comboios": lista,
	})
	escreverJSON(w, r, corpo)
}

// metros entre dois pontos (fórmula de haversine).
func metros(lat1, lon1, lat2, lon2 float64) float64 {
	const raio = 6371000.0
	rad := math.Pi / 180
	dLat := (lat2 - lat1) * rad
	dLon := (lon2 - lon1) * rad
	h := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * raio * math.Asin(math.Sqrt(h))
}

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}
