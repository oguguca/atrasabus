package olhovivo

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const tokenTeste = "token-de-teste-123"

// apiFalsa imita a Olho Vivo: login com token certo devolve "true" e um
// cookie; /Posicao só responde com o cookie, senão 401.
type apiFalsa struct {
	logins       atomic.Int32
	sessaoValida atomic.Bool
}

func (a *apiFalsa) handler(t *testing.T) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /Login/Autenticar", func(w http.ResponseWriter, r *http.Request) {
		a.logins.Add(1)
		if r.ContentLength != 0 {
			t.Errorf("login deveria ir sem corpo, veio Content-Length %d", r.ContentLength)
		}
		if r.URL.Query().Get("token") != tokenTeste {
			w.Write([]byte("false"))
			return
		}
		a.sessaoValida.Store(true)
		http.SetCookie(w, &http.Cookie{Name: "apiCredentials", Value: "sessao-ok", Path: "/"})
		w.Write([]byte("true"))
	})
	mux.HandleFunc("GET /Posicao", func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie("apiCredentials")
		if err != nil || c.Value != "sessao-ok" || !a.sessaoValida.Load() {
			http.Error(w, "Authorization has been denied for this request.", http.StatusUnauthorized)
			return
		}
		w.Write([]byte(`{"hr":"10:00","l":[]}`))
	})
	return mux
}

func novoTeste(t *testing.T, token string) (*Cliente, *apiFalsa) {
	t.Helper()
	api := &apiFalsa{}
	srv := httptest.NewServer(api.handler(t))
	t.Cleanup(srv.Close)

	c, err := NovoCliente(srv.URL, token, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return c, api
}

func TestAutenticarEBuscarPosicoes(t *testing.T) {
	c, api := novoTeste(t, tokenTeste)
	ctx := context.Background()

	if err := c.Autenticar(ctx); err != nil {
		t.Fatalf("Autenticar: %v", err)
	}
	corpo, err := c.Posicoes(ctx)
	if err != nil {
		t.Fatalf("Posicoes: %v", err)
	}
	if !strings.Contains(string(corpo), `"hr":"10:00"`) {
		t.Errorf("corpo inesperado: %s", corpo)
	}
	if n := api.logins.Load(); n != 1 {
		t.Errorf("esperava 1 login, houve %d", n)
	}
}

func TestTokenRecusado(t *testing.T) {
	c, _ := novoTeste(t, "token-errado")

	err := c.Autenticar(context.Background())
	if !errors.Is(err, ErrTokenRecusado) {
		t.Fatalf("esperava ErrTokenRecusado, veio %v", err)
	}
}

func TestPosicoesRefazLoginQuandoSessaoExpira(t *testing.T) {
	c, api := novoTeste(t, tokenTeste)
	ctx := context.Background()

	if err := c.Autenticar(ctx); err != nil {
		t.Fatal(err)
	}
	api.sessaoValida.Store(false) // simula o cookie expirando no servidor

	if _, err := c.Posicoes(ctx); err != nil {
		t.Fatalf("Posicoes deveria se recuperar sozinha: %v", err)
	}
	if n := api.logins.Load(); n != 2 {
		t.Errorf("esperava 2 logins (inicial + relogin), houve %d", n)
	}
}

func TestPosicoesSemLoginFazLoginSozinha(t *testing.T) {
	c, api := novoTeste(t, tokenTeste)

	if _, err := c.Posicoes(context.Background()); err != nil {
		t.Fatalf("Posicoes: %v", err)
	}
	if n := api.logins.Load(); n != 1 {
		t.Errorf("esperava 1 login, houve %d", n)
	}
}

func TestErroStatus5xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(srv.Close)

	c, err := NovoCliente(srv.URL, tokenTeste, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Posicoes(context.Background())

	var es *ErroStatus
	if !errors.As(err, &es) || es.Status != http.StatusServiceUnavailable {
		t.Fatalf("esperava ErroStatus 503, veio %v", err)
	}
}

func TestErroDeRedeNaoVazaToken(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	endereco := srv.URL
	srv.Close() // servidor fechado: a conexão vai falhar

	c, err := NovoCliente(endereco, tokenTeste, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	err = c.Autenticar(context.Background())
	if err == nil {
		t.Fatal("esperava erro de conexão")
	}
	if strings.Contains(err.Error(), tokenTeste) {
		t.Errorf("mensagem de erro contém o token: %v", err)
	}
}
