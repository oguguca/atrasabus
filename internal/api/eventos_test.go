package api

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// lerEvento lê linhas até um evento "coleta" e devolve o data dele.
func lerEvento(t *testing.T, linhas *bufio.Scanner) string {
	t.Helper()
	pronto := make(chan string, 1)
	go func() {
		evento := ""
		for linhas.Scan() {
			l := linhas.Text()
			switch {
			case strings.HasPrefix(l, "event: "):
				evento = strings.TrimPrefix(l, "event: ")
			case strings.HasPrefix(l, "data: ") && evento == "coleta":
				pronto <- strings.TrimPrefix(l, "data: ")
				return
			}
		}
		pronto <- ""
	}()
	select {
	case d := <-pronto:
		return d
	case <-time.After(2 * time.Second):
		t.Fatal("nenhum evento em 2 s")
		return ""
	}
}

func TestEventosAvisaColetaNova(t *testing.T) {
	s := novoServidor(t)
	primeira := time.Date(2026, 12, 15, 19, 0, 0, 0, time.UTC)
	s.Atualizar(posicoesTeste(), primeira)

	srv := httptest.NewServer(s.Rotas())
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/eventos", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("Content-Type %q", ct)
	}
	linhas := bufio.NewScanner(resp.Body)

	// Ao conectar, já diz qual é a coleta atual.
	if d := lerEvento(t, linhas); d != primeira.Format(time.RFC3339) {
		t.Fatalf("primeiro evento %q", d)
	}

	// Coleta nova: o aviso chega sem o site perguntar.
	segunda := primeira.Add(10 * time.Second)
	s.Atualizar(posicoesTeste(), segunda)
	if d := lerEvento(t, linhas); d != segunda.Format(time.RFC3339) {
		t.Fatalf("segundo evento %q", d)
	}
}
