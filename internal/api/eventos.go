package api

import (
	"fmt"
	"net/http"
	"sync"
	"time"
)

// avisador acorda quem está esperando uma coleta nova. Cada espera recebe o
// mesmo canal; avisar fecha esse canal (acorda todos de uma vez) e o próximo
// a esperar ganha um canal novo.
type avisador struct {
	mu sync.Mutex
	ch chan struct{}
}

func (a *avisador) esperar() <-chan struct{} {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ch == nil {
		a.ch = make(chan struct{})
	}
	return a.ch
}

func (a *avisador) avisar() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ch != nil {
		close(a.ch)
		a.ch = nil
	}
}

// Sem coleta nova por esse tempo, manda um comentário para a conexão não ser
// derrubada por inatividade no caminho.
const pulsoEventos = 25 * time.Second

// GET /api/eventos (Server-Sent Events): avisa o site a cada coleta nova,
// para ele buscar as posições na hora em vez de perguntar de tempos em
// tempos. O aviso só leva o horário da coleta; as posições continuam vindo de
// /api/posicoes, filtradas pela área que cada tela mostra.
func (s *Servidor) eventos(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	rc := http.NewResponseController(w)

	enviar := func(texto string) bool {
		// O WriteTimeout do servidor (30 s) derrubaria a conexão: cada
		// envio ganha um prazo próprio.
		rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if _, err := fmt.Fprint(w, texto); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	coleta := func() string {
		if e := s.atual.Load(); e != nil {
			return fmt.Sprintf("event: coleta\ndata: %s\n\n", e.coletadoEm.Format(time.RFC3339))
		}
		return ""
	}

	// O canal de espera vem antes de ler a coleta: uma coleta que chegue no
	// meio acorda o laço em vez de passar despercebida.
	espera := s.novaColeta.esperar()

	// Ao conectar: em quanto tempo tentar de novo se cair, e a coleta atual.
	if !enviar("retry: 3000\n\n" + coleta()) {
		return
	}
	pulso := time.NewTicker(pulsoEventos)
	defer pulso.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-pulso.C:
			if !enviar(": pulso\n\n") {
				return
			}
		case <-espera:
			espera = s.novaColeta.esperar()
			if !enviar(coleta()) {
				return
			}
		}
	}
}
