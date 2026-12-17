// Package api serve para o site o que a SPTrans informa agora: a posição da
// frota, as paradas, a previsão de chegada e os ônibus andando grudados.
//
// A cada coleta, Atualizar monta um estado novo e imutável e troca o ponteiro
// de forma atômica. As requisições só leem esse estado: não há trava, e uma
// requisição nunca vê uma coleta pela metade.
package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/oguguca/atrasabus/internal/olhovivo"
)

// Campos descreve a ordem dos valores em cada veículo da resposta. Cada
// veículo vai como lista, e não como objeto, para a resposta da frota inteira
// (uns 8 mil ônibus) ficar com menos da metade do tamanho.
var Campos = []string{"prefixo", "linha", "id_linha", "sentido", "destino", "lat", "lon", "horario", "acessivel", "parado_desde"}

type veiculo struct {
	prefixo     string
	linha       string // letreiro, ex.: "8000-10"
	idLinha     int    // código da linha na SPTrans; muda com o sentido
	sentido     int
	destino     string
	lat, lon    float64
	horario     int64 // segundos desde 1970 (UTC) da posição informada pelo ônibus
	acessivel   bool
	paradoDesde int64 // desde quando está parado no mesmo lugar; 0 se está rodando
}

func (v veiculo) lista() []any {
	return []any{v.prefixo, v.linha, v.idLinha, v.sentido, v.destino, v.lat, v.lon, v.horario, v.acessivel, v.paradoDesde}
}

type infoLinha struct {
	letreiro  string
	sentido   int
	destino   string
	terminais [2]string // lt0 e lt1: as duas pontas da linha
}

type estado struct {
	coletadoEm    time.Time
	horaAPI       string
	referenciaGPS int64 // "agora" da frota pelo relógio da SPTrans (ver referenciaGPS)
	veiculos      []veiculo
	linhas        map[int]infoLinha
	historico     historicoPosicoes // posições dos últimos minutos, para saber quem está rodando
	observando    time.Time         // desde quando há histórico (primeira coleta)
	ancoras       ancoras           // onde cada ônibus parou e desde quando
	parados       int               // quantos estão parados na cidade inteira
	comboios      []comboio
	todosGzip     []byte // resposta completa, já comprimida (a mais pedida)
}

// Fonte é o que a API precisa da SPTrans além das posições. O
// *olhovivo.Cliente cumpre esta interface; os testes usam uma falsa.
type Fonte interface {
	ParadasPorLinha(ctx context.Context, codigoLinha int) ([]olhovivo.Parada, error)
	PrevisaoParada(ctx context.Context, codigoParada int) (*olhovivo.Previsao, error)
}

// Servidor guarda o estado atual e atende as rotas /api.
type Servidor struct {
	atual       atomic.Pointer[estado]
	aquecido    atomic.Pointer[estado] // histórico lido do disco, nunca servido (ver Aquecer)
	idadeMaxima time.Duration          // além disso, /api/saude responde 503
	fonte       Fonte
	paradas     *cache[int, []olhovivo.Parada]
	previsoes   *cache[int, []byte]
	viagem      viagem
	malha       atomic.Pointer[malha] // paradas e trajetos oficiais (depois do GTFS)
	novaColeta  avisador              // acorda /api/eventos a cada Atualizar
	log         *slog.Logger
}

// Novo cria um Servidor. idadeMaxima é quanto tempo sem coleta nova ainda é
// considerado saudável (por exemplo, 3 intervalos de coleta).
func Novo(idadeMaxima time.Duration, fonte Fonte, log *slog.Logger) *Servidor {
	s := &Servidor{
		idadeMaxima: idadeMaxima,
		fonte:       fonte,
		// As paradas de uma linha quase nunca mudam; a previsão muda a cada
		// posição nova dos ônibus, que chega mais ou menos a cada 40 s.
		paradas:   novoCache[int, []olhovivo.Parada](12*time.Hour, 2*time.Minute),
		previsoes: novoCache[int, []byte](20*time.Second, 10*time.Second),
		log:       log,
	}
	s.viagem.iniciar()
	return s
}

// Atualizar troca o estado pela coleta nova, que passa a ser servida.
func (s *Servidor) Atualizar(pos *olhovivo.Posicoes, coletadoEm time.Time) {
	anterior := s.atual.Load()
	if anterior == nil {
		anterior = s.aquecido.Load() // primeira coleta: continua o histórico do disco
	}
	e := montar(pos, coletadoEm, anterior)
	gz, err := comprimir(e.resposta(e.veiculos))
	if err != nil {
		s.log.Error("falha ao pré-comprimir resposta", "erro", err)
	}
	e.todosGzip = gz
	s.atual.Store(e)
	s.novaColeta.avisar() // depois do Store: quem acordar já lê a coleta nova
}

// Aquecer passa uma coleta antiga (lida do disco ao reiniciar) pelo
// histórico, sem servi-la: o mapa só mostra coleta ao vivo. Serve para a
// primeira coleta ao vivo já saber quem está parado há muito tempo e quem
// anda grudado. Chame antes da primeira Atualizar, em ordem de horário.
func (s *Servidor) Aquecer(pos *olhovivo.Posicoes, coletadoEm time.Time) {
	s.aquecido.Store(montar(pos, coletadoEm, s.aquecido.Load()))
}

// montar monta o estado de uma coleta, continuando o histórico de anterior
// (que pode ser nil).
func montar(pos *olhovivo.Posicoes, coletadoEm time.Time, a *estado) *estado {
	vs := make([]veiculo, 0, pos.TotalVeiculos())
	linhas := make(map[int]infoLinha, len(pos.Linhas))
	for _, l := range pos.Linhas {
		destino := l.Destino()
		linhas[l.Codigo] = infoLinha{letreiro: l.Letreiro, sentido: l.Sentido, destino: destino,
			terminais: [2]string{l.TerminalPrincipal, l.TerminalSecundario}}
		for _, v := range l.Veiculos {
			vs = append(vs, veiculo{
				prefixo:   string(v.Prefixo),
				linha:     l.Letreiro,
				idLinha:   l.Codigo,
				sentido:   l.Sentido,
				destino:   destino,
				lat:       v.Lat,
				lon:       v.Lon,
				horario:   v.Horario.Unix(),
				acessivel: v.Acessivel,
			})
		}
	}

	ref := referenciaGPS(vs)
	vs = semGPSVelho(vs, ref)
	e := &estado{coletadoEm: coletadoEm.UTC(), horaAPI: pos.Hora, referenciaGPS: ref, veiculos: vs, linhas: linhas}
	var historicoAntes historicoPosicoes
	var ancorasAntes ancoras
	e.observando = e.coletadoEm
	if a != nil {
		historicoAntes = a.historico
		ancorasAntes = a.ancoras
		e.observando = a.observando
	}
	e.ancoras = acompanharParados(ancorasAntes, vs, e.coletadoEm)
	e.parados = marcarParados(vs, e.ancoras)
	e.historico = acompanharMovimento(historicoAntes, vs)
	e.comboios = acharComboios(vs, e.historico, e.coletadoEm)
	return e
}

type corpoPosicoes struct {
	ColetadoEm string `json:"coletado_em"`
	HoraAPI    string `json:"hora_api"`
	// Para o site medir a idade de cada posição sem confiar no relógio do
	// celular: idade = (referencia_gps - horario) + (agora - coletado_em),
	// com "agora" pelo cabeçalho Date desta resposta.
	ReferenciaGPS int64    `json:"referencia_gps"`
	Total         int      `json:"total"`
	Cidade        int      `json:"total_cidade"`
	Parados       int      `json:"parados_cidade"` // dos da cidade, quantos estão parados
	Campos        []string `json:"campos"`
	Veiculos      [][]any  `json:"veiculos"`
}

func (e *estado) resposta(vs []veiculo) []byte {
	lista := make([][]any, len(vs))
	for i, v := range vs {
		lista[i] = v.lista()
	}
	b, _ := json.Marshal(corpoPosicoes{
		ColetadoEm:    e.coletadoEm.Format(time.RFC3339),
		HoraAPI:       e.horaAPI,
		ReferenciaGPS: e.referenciaGPS,
		Total:         len(vs),
		Cidade:        len(e.veiculos),
		Parados:       e.parados,
		Campos:        Campos,
		Veiculos:      lista,
	})
	return b
}

// Rotas devolve o handler das rotas /api/.
func (s *Servidor) Rotas() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/posicoes", s.posicoes)
	mux.HandleFunc("GET /api/comboios", s.rotaComboios)
	mux.HandleFunc("GET /api/paradas", s.rotaParadas)
	mux.HandleFunc("GET /api/previsao", s.rotaPrevisao)
	mux.HandleFunc("GET /api/trajeto", s.rotaTrajeto)
	mux.HandleFunc("GET /api/saude", s.saude)
	mux.HandleFunc("GET /api/eventos", s.eventos)
	s.rotasViagem(mux)
	return mux
}

// GET /api/posicoes[?bbox=oeste,sul,leste,norte][&linha=id]
func (s *Servidor) posicoes(w http.ResponseWriter, r *http.Request) {
	e := s.atual.Load()
	if e == nil {
		http.Error(w, "ainda não há coleta: tente de novo em alguns segundos", http.StatusServiceUnavailable)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	aceitaGzip := strings.Contains(r.Header.Get("Accept-Encoding"), "gzip")

	bboxTexto := r.URL.Query().Get("bbox")
	linhaTexto := r.URL.Query().Get("linha")
	if valores, ok := r.URL.Query()["trecho"]; ok {
		ts, err := lerTrechos(valores)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		escreverJSON(w, r, e.resposta(e.daRota(ts)))
		return
	}
	if bboxTexto == "" && linhaTexto == "" {
		if aceitaGzip && e.todosGzip != nil {
			w.Header().Set("Content-Encoding", "gzip")
			w.Write(e.todosGzip)
			return
		}
		w.Write(e.resposta(e.veiculos))
		return
	}

	caixa := bbox{oeste: -180, sul: -90, leste: 180, norte: 90}
	if bboxTexto != "" {
		var err error
		if caixa, err = lerBBox(bboxTexto); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	idLinha := 0
	if linhaTexto != "" {
		var err error
		if idLinha, err = strconv.Atoi(linhaTexto); err != nil || idLinha <= 0 {
			http.Error(w, "linha deve ser o código numérico da linha (id_linha)", http.StatusBadRequest)
			return
		}
	}
	dentro := make([]veiculo, 0, 256)
	for _, v := range e.veiculos {
		if caixa.contem(v.lon, v.lat) && (idLinha == 0 || v.idLinha == idLinha) {
			dentro = append(dentro, v)
		}
	}
	escreverJSON(w, r, e.resposta(dentro))
}

// escreverJSON manda o corpo, comprimido se o navegador aceitar e valer a pena.
func escreverJSON(w http.ResponseWriter, r *http.Request, corpo []byte) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") && len(corpo) > 1024 {
		if gz, err := comprimir(corpo); err == nil {
			w.Header().Set("Content-Encoding", "gzip")
			w.Write(gz)
			return
		}
	}
	w.Write(corpo)
}

// GET /api/saude: 200 se a última coleta é recente, 503 se não.
func (s *Servidor) saude(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	e := s.atual.Load()
	if e == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprint(w, `{"ok":false,"motivo":"nenhuma coleta ainda"}`)
		return
	}
	idade := time.Since(e.coletadoEm)
	ok := idade <= s.idadeMaxima
	if !ok {
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	json.NewEncoder(w).Encode(map[string]any{
		"ok":            ok,
		"ultima_coleta": e.coletadoEm.Format(time.RFC3339),
		"idade_s":       int(idade.Seconds()),
		"veiculos":      len(e.veiculos),
	})
}

type bbox struct{ oeste, sul, leste, norte float64 }

func (b bbox) contem(lon, lat float64) bool {
	return lon >= b.oeste && lon <= b.leste && lat >= b.sul && lat <= b.norte
}

func lerBBox(s string) (bbox, error) {
	partes := strings.Split(s, ",")
	if len(partes) != 4 {
		return bbox{}, fmt.Errorf("bbox deve ter 4 números: oeste,sul,leste,norte")
	}
	var n [4]float64
	for i, p := range partes {
		v, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil {
			return bbox{}, fmt.Errorf("bbox: %q não é número", p)
		}
		n[i] = v
	}
	b := bbox{oeste: n[0], sul: n[1], leste: n[2], norte: n[3]}
	if b.oeste > b.leste || b.sul > b.norte || b.oeste < -180 || b.leste > 180 || b.sul < -90 || b.norte > 90 {
		return bbox{}, fmt.Errorf("bbox fora de ordem ou de limite: use oeste,sul,leste,norte")
	}
	return b, nil
}

func comprimir(b []byte) ([]byte, error) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if _, err := gz.Write(b); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
