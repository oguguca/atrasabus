// Package api serve a posição mais recente da frota para o site.
//
// A cada coleta, Atualizar monta um estado novo e imutável e troca o ponteiro
// de forma atômica. As requisições só leem esse estado: não há trava, e uma
// requisição nunca vê uma coleta pela metade.
package api

import (
	"bytes"
	"compress/gzip"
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
var Campos = []string{"prefixo", "linha", "sentido", "destino", "lat", "lon", "horario", "acessivel"}

type veiculo struct {
	prefixo   string
	linha     string
	sentido   int
	destino   string
	lat, lon  float64
	horario   int64 // segundos desde 1970 (UTC) da posição informada pelo ônibus
	acessivel bool
}

func (v veiculo) lista() []any {
	return []any{v.prefixo, v.linha, v.sentido, v.destino, v.lat, v.lon, v.horario, v.acessivel}
}

type estado struct {
	coletadoEm time.Time
	horaAPI    string
	veiculos   []veiculo
	todosGzip  []byte // resposta completa, já comprimida (a mais pedida)
}

// Servidor guarda o estado atual e atende as rotas /api.
type Servidor struct {
	atual       atomic.Pointer[estado]
	idadeMaxima time.Duration // além disso, /api/saude responde 503
	log         *slog.Logger
}

// Novo cria um Servidor. idadeMaxima é quanto tempo sem coleta nova ainda é
// considerado saudável (por exemplo, 3 intervalos de coleta).
func Novo(idadeMaxima time.Duration, log *slog.Logger) *Servidor {
	return &Servidor{idadeMaxima: idadeMaxima, log: log}
}

// Atualizar troca o estado pela coleta nova.
func (s *Servidor) Atualizar(pos *olhovivo.Posicoes, coletadoEm time.Time) {
	vs := make([]veiculo, 0, pos.TotalVeiculos())
	for _, l := range pos.Linhas {
		for _, v := range l.Veiculos {
			vs = append(vs, veiculo{
				prefixo:   string(v.Prefixo),
				linha:     l.Letreiro,
				sentido:   l.Sentido,
				destino:   l.Destino,
				lat:       v.Lat,
				lon:       v.Lon,
				horario:   v.Horario.Unix(),
				acessivel: v.Acessivel,
			})
		}
	}

	e := &estado{coletadoEm: coletadoEm.UTC(), horaAPI: pos.Hora, veiculos: vs}
	gz, err := comprimir(e.resposta(vs))
	if err != nil {
		s.log.Error("falha ao pré-comprimir resposta", "erro", err)
	}
	e.todosGzip = gz
	s.atual.Store(e)
}

type corpoPosicoes struct {
	ColetadoEm string   `json:"coletado_em"`
	HoraAPI    string   `json:"hora_api"`
	Total      int      `json:"total"`
	Cidade     int      `json:"total_cidade"`
	Campos     []string `json:"campos"`
	Veiculos   [][]any  `json:"veiculos"`
}

func (e *estado) resposta(vs []veiculo) []byte {
	lista := make([][]any, len(vs))
	for i, v := range vs {
		lista[i] = v.lista()
	}
	b, _ := json.Marshal(corpoPosicoes{
		ColetadoEm: e.coletadoEm.Format(time.RFC3339),
		HoraAPI:    e.horaAPI,
		Total:      len(vs),
		Cidade:     len(e.veiculos),
		Campos:     Campos,
		Veiculos:   lista,
	})
	return b
}

// Rotas devolve o handler das rotas /api/.
func (s *Servidor) Rotas() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/posicoes", s.posicoes)
	mux.HandleFunc("GET /api/saude", s.saude)
	return mux
}

// GET /api/posicoes[?bbox=oeste,sul,leste,norte]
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
	if bboxTexto == "" {
		if aceitaGzip && e.todosGzip != nil {
			w.Header().Set("Content-Encoding", "gzip")
			w.Write(e.todosGzip)
			return
		}
		w.Write(e.resposta(e.veiculos))
		return
	}

	caixa, err := lerBBox(bboxTexto)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	dentro := make([]veiculo, 0, 256)
	for _, v := range e.veiculos {
		if caixa.contem(v.lon, v.lat) {
			dentro = append(dentro, v)
		}
	}
	corpo := e.resposta(dentro)
	if aceitaGzip && len(corpo) > 1024 {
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
