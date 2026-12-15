package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/oguguca/atrasabus/internal/ia"
	"github.com/oguguca/atrasabus/internal/lugares"
	"github.com/oguguca/atrasabus/internal/rota"
)

// Situação do planejador de rotas.
const (
	RotasCarregando = "carregando"
	RotasSemGTFS    = "sem_gtfs"
	RotasErro       = "erro"
	RotasOK         = "ok"
)

// BuscadorLugares acha coordenadas a partir de um texto.
type BuscadorLugares interface {
	Buscar(ctx context.Context, texto string) ([]lugares.Lugar, error)
}

// viagem reúne o que a aba "Para onde vamos" usa.
type viagem struct {
	planejador atomic.Pointer[rota.Planejador]
	situacao   atomic.Value // string
	lugares    BuscadorLugares
	corretor   atomic.Pointer[lugares.Corretor] // erros de digitação (depois do GTFS)
	gerador    ia.Gerador
	modelo     func() string

	explicacoes *cache[string, string]
	limite      limitador
	agora       func() time.Time // relógio (os testes trocam)
}

// DefinirPlanejador liga o cálculo de rotas (depois de carregar o GTFS).
func (s *Servidor) DefinirPlanejador(p *rota.Planejador) {
	s.viagem.planejador.Store(p)
	s.viagem.situacao.Store(RotasOK)
}

// DefinirSituacaoRotas informa por que ainda não há rotas.
func (s *Servidor) DefinirSituacaoRotas(situacao string) { s.viagem.situacao.Store(situacao) }

// DefinirLugares liga a busca de endereços.
func (s *Servidor) DefinirLugares(b BuscadorLugares) { s.viagem.lugares = b }

// DefinirCorretor liga a correção de erros de digitação na busca.
func (s *Servidor) DefinirCorretor(c *lugares.Corretor) { s.viagem.corretor.Store(c) }

// DefinirIA liga a explicação das rotas. modelo informa o modelo em uso.
func (s *Servidor) DefinirIA(g ia.Gerador, modelo func() string) {
	s.viagem.gerador = g
	s.viagem.modelo = modelo
}

// prazoIA é quanto a explicação pode demorar. Fica abaixo do WriteTimeout
// do servidor (30 s). Se a pessoa desistir antes, a resposta que chegar
// depois fica no cache para o próximo clique.
const prazoIA = 28 * time.Second

func (v *viagem) iniciar() {
	v.explicacoes = novoCache[string, string](10*time.Minute, 0)
	v.explicacoes.prazo = prazoIA
	v.limite.porMinuto = 8
	v.situacao.Store(RotasCarregando)
	v.agora = time.Now
}

func (s *Servidor) rotasViagem(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/viagem/estado", s.rotaEstadoViagem)
	mux.HandleFunc("GET /api/lugares", s.rotaLugares)
	mux.HandleFunc("GET /api/rota", s.rotaRota)
	mux.HandleFunc("POST /api/rota/explicar", s.rotaExplicar)
}

func responderJSON(w http.ResponseWriter, r *http.Request, status int, v any) {
	corpo, _ := json.Marshal(v)
	w.Header().Set("Cache-Control", "no-store")
	if status != http.StatusOK {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		w.Write(corpo)
		return
	}
	escreverJSON(w, r, corpo)
}

func erroJSON(w http.ResponseWriter, r *http.Request, status int, codigo, mensagem string) {
	responderJSON(w, r, status, map[string]string{"erro": codigo, "mensagem": mensagem})
}

// GET /api/viagem/estado: o que está disponível agora.
func (s *Servidor) rotaEstadoViagem(w http.ResponseWriter, r *http.Request) {
	responderJSON(w, r, http.StatusOK, map[string]any{
		"rotas":   s.viagem.situacao.Load(),
		"lugares": s.viagem.lugares != nil,
		"ia":      s.viagem.gerador != nil,
	})
}

// GET /api/lugares?q=texto
func (s *Servidor) rotaLugares(w http.ResponseWriter, r *http.Request) {
	if s.viagem.lugares == nil {
		erroJSON(w, r, http.StatusServiceUnavailable, "sem_busca", "A busca de endereços está desligada.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	q := r.URL.Query().Get("q")
	ls, err := s.viagem.lugares.Buscar(ctx, q)
	// Nada achado: talvez erro de digitação. Corrige e busca de novo,
	// avisando o que foi buscado de verdade.
	if err == nil && len(ls) == 0 {
		if q2 := s.viagem.corretor.Load().Corrigir(q); q2 != q {
			if ls2, err2 := s.viagem.lugares.Buscar(ctx, q2); err2 == nil && len(ls2) > 0 {
				responderJSON(w, r, http.StatusOK, map[string]any{"lugares": ls2, "corrigido": q2})
				return
			}
		}
	}
	switch {
	case errors.Is(err, lugares.ErrTextoInvalido):
		erroJSON(w, r, http.StatusBadRequest, "texto", "Escreva de 3 a 120 letras.")
	case err != nil:
		s.log.Warn("busca de lugar", "erro", err)
		erroJSON(w, r, http.StatusBadGateway, "busca", "A busca de endereços não respondeu. Tente de novo.")
	default:
		responderJSON(w, r, http.StatusOK, map[string]any{"lugares": ls})
	}
}

// Retângulo aceito para origem e destino: Grande São Paulo.
func dentroDeSP(c rota.Coordenada) bool {
	return c.Lat > -24.1 && c.Lat < -23.2 && c.Lon > -47.2 && c.Lon < -46.0
}

func lerCoordenada(s string) (rota.Coordenada, bool) {
	partes := strings.Split(s, ",")
	if len(partes) != 2 {
		return rota.Coordenada{}, false
	}
	lat, err1 := strconv.ParseFloat(strings.TrimSpace(partes[0]), 64)
	lon, err2 := strconv.ParseFloat(strings.TrimSpace(partes[1]), 64)
	c := rota.Coordenada{Lat: lat, Lon: lon}
	return c, err1 == nil && err2 == nil && dentroDeSP(c)
}

// GET /api/rota?de=lat,lon&para=lat,lon: opções para sair agora.
func (s *Servidor) rotaRota(w http.ResponseWriter, r *http.Request) {
	p := s.viagem.planejador.Load()
	if p == nil {
		situacao, _ := s.viagem.situacao.Load().(string)
		msg := "Ainda carregando as linhas e horários oficiais. Tente em alguns segundos."
		if situacao == RotasSemGTFS {
			msg = "As linhas e horários oficiais (GTFS) ainda não foram instalados no servidor."
		} else if situacao == RotasErro {
			msg = "Não deu para ler as linhas e horários oficiais (GTFS)."
		}
		erroJSON(w, r, http.StatusServiceUnavailable, situacao, msg)
		return
	}
	de, ok1 := lerCoordenada(r.URL.Query().Get("de"))
	para, ok2 := lerCoordenada(r.URL.Query().Get("para"))
	if !ok1 || !ok2 {
		erroJSON(w, r, http.StatusBadRequest, "coordenadas", "Origem e destino precisam estar na Grande São Paulo (de=lat,lon&para=lat,lon).")
		return
	}
	agora := s.viagem.agora()
	ops, err := p.Planejar(de, para, agora)
	if errors.Is(err, rota.ErrForaDaArea) {
		erroJSON(w, r, http.StatusUnprocessableEntity, "sem_parada", "Não há parada de ônibus, metrô ou trem a até 1 km da origem ou do destino.")
		return
	}
	if err != nil {
		s.log.Error("calculando rota", "erro", err)
		erroJSON(w, r, http.StatusInternalServerError, "rota", "Erro ao calcular a rota.")
		return
	}
	if ops == nil {
		ops = []rota.Opcao{}
	}
	responderJSON(w, r, http.StatusOK, map[string]any{"calculado_em": agora.Format(time.RFC3339), "opcoes": ops})
}

type pedidoExplicar struct {
	Destino string     `json:"destino"`
	Opcao   rota.Opcao `json:"opcao"`
}

// POST /api/rota/explicar {destino, opcao}: a IA explica a opção.
func (s *Servidor) rotaExplicar(w http.ResponseWriter, r *http.Request) {
	if s.viagem.gerador == nil {
		erroJSON(w, r, http.StatusServiceUnavailable, "sem_ia", "A explicação por IA não está ligada neste servidor.")
		return
	}
	bruto, err := io.ReadAll(io.LimitReader(r.Body, 64<<10+1))
	if err != nil || len(bruto) > 64<<10 {
		erroJSON(w, r, http.StatusRequestEntityTooLarge, "grande", "Pedido grande demais.")
		return
	}
	var p pedidoExplicar
	if err := json.Unmarshal(bruto, &p); err != nil || len(p.Opcao.Trechos) == 0 || len(p.Opcao.Trechos) > 20 {
		erroJSON(w, r, http.StatusBadRequest, "pedido", "Mande o destino e uma opção de rota.")
		return
	}
	p.Destino = strings.TrimSpace(p.Destino)
	if n := len([]rune(p.Destino)); n == 0 || n > 120 {
		p.Destino = "o destino"
	}
	// Mesma opção pedida de novo (outra pessoa, ou recarregou a página): cache.
	soma := sha256.Sum256(bruto)
	chave := hex.EncodeToString(soma[:])

	ctx, cancel := context.WithTimeout(r.Context(), prazoIA)
	defer cancel()
	inicio := time.Now()
	texto, err := s.viagem.explicacoes.pegar(ctx, chave, func(c context.Context) (string, error) {
		if !s.viagem.limite.permitir() {
			return "", ia.ErrLimite
		}
		return ia.Explicar(c, s.viagem.gerador, p.Destino, p.Opcao)
	})
	switch {
	case err == nil:
		modelo := ""
		if s.viagem.modelo != nil {
			modelo = s.viagem.modelo()
		}
		s.log.Info("explicação da rota", "modelo", modelo, "duracao", time.Since(inicio).Round(time.Millisecond))
		responderJSON(w, r, http.StatusOK, map[string]string{"texto": texto, "modelo": modelo})
	case errors.Is(err, ia.ErrInventou):
		s.log.Warn("explicação descartada", "erro", err)
		erroJSON(w, r, http.StatusUnprocessableEntity, "inventou", "A IA citou uma linha que não está nesta rota, então a explicação foi descartada. Siga os passos abaixo, que vêm dos dados oficiais.")
	case errors.Is(err, ia.ErrLimite):
		erroJSON(w, r, http.StatusTooManyRequests, "limite", "Muitas explicações agora. Tente de novo em um minuto.")
	case errors.Is(err, ia.ErrChave):
		s.log.Error("chave do Gemini recusada")
		erroJSON(w, r, http.StatusServiceUnavailable, "chave", "A chave da IA foi recusada pelo Google.")
	case errors.Is(err, ia.ErrSobrecarga):
		s.log.Warn("explicação da rota", "erro", err)
		erroJSON(w, r, http.StatusServiceUnavailable, "sobrecarga", "A IA do Google está sobrecarregada agora. Tente de novo daqui a pouco.")
	case errors.Is(err, context.DeadlineExceeded):
		s.log.Warn("explicação da rota", "erro", err)
		erroJSON(w, r, http.StatusGatewayTimeout, "demorou", "A IA demorou demais para responder.")
	default:
		s.log.Warn("explicação da rota", "erro", err)
		erroJSON(w, r, http.StatusBadGateway, "ia", "A IA não respondeu agora.")
	}
}

// limitador deixa passar no máximo porMinuto chamadas por minuto. Protege
// a cota gratuita do Gemini.
type limitador struct {
	porMinuto int
	mu        sync.Mutex
	chamadas  []time.Time
}

func (l *limitador) permitir() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	agora := time.Now()
	recentes := l.chamadas[:0]
	for _, t := range l.chamadas {
		if agora.Sub(t) < time.Minute {
			recentes = append(recentes, t)
		}
	}
	l.chamadas = recentes
	if len(l.chamadas) >= l.porMinuto {
		return false
	}
	l.chamadas = append(l.chamadas, agora)
	return true
}
