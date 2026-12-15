package ia

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const listaModelos = `{"models":[
	{"name":"models/gemini-3.5-flash","supportedGenerationMethods":["generateContent"]},
	{"name":"models/gemini-3.8-flash","supportedGenerationMethods":["generateContent"]},
	{"name":"models/gemini-3.9-flash-lite","supportedGenerationMethods":["generateContent"]},
	{"name":"models/gemini-4.0-flash-preview","supportedGenerationMethods":["generateContent"]},
	{"name":"models/gemini-embedding-2","supportedGenerationMethods":["embedContent"]}]}`

func geminiFalso(t *testing.T, status int) (*httptest.Server, *string) {
	usado := new(string)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "chave-teste" {
			t.Errorf("chave não veio no cabeçalho")
		}
		if strings.Contains(r.URL.RawQuery, "chave-teste") {
			t.Errorf("chave não pode ir na URL")
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/models":
			w.Write([]byte(listaModelos))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, ":generateContent"):
			*usado = strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/models/"), ":generateContent")
			var corpo map[string]any
			json.NewDecoder(r.Body).Decode(&corpo)
			if corpo["systemInstruction"] == nil {
				t.Errorf("faltou a instrução de sistema")
			}
			w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"1. Pegue o 8000-10."}]},"finishReason":"STOP"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	return srv, usado
}

func TestEscolheFlashEstavelMaisNovo(t *testing.T) {
	srv, usado := geminiFalso(t, http.StatusOK)
	defer srv.Close()
	c := Novo(srv.URL, "chave-teste", "")
	texto, err := c.Gerar(context.Background(), "instrução", "pedido")
	if err != nil {
		t.Fatal(err)
	}
	if texto != "1. Pegue o 8000-10." {
		t.Errorf("texto: %q", texto)
	}
	// 3.8 flash: mais novo estável; "preview" e "lite" ficam atrás.
	if *usado != "gemini-3.8-flash" || c.Modelo() != "gemini-3.8-flash" {
		t.Errorf("modelo usado %q", *usado)
	}
}

func TestModeloFixoNaoLista(t *testing.T) {
	srv, usado := geminiFalso(t, http.StatusOK)
	defer srv.Close()
	c := Novo(srv.URL, "chave-teste", "models/gemini-3.5-flash")
	if _, err := c.Gerar(context.Background(), "i", "p"); err != nil {
		t.Fatal(err)
	}
	if *usado != "gemini-3.5-flash" {
		t.Errorf("modelo usado %q", *usado)
	}
}

func TestErrosDeChaveELimite(t *testing.T) {
	for status, quer := range map[int]error{http.StatusForbidden: ErrChave, http.StatusTooManyRequests: ErrLimite} {
		srv, _ := geminiFalso(t, status)
		c := Novo(srv.URL, "chave-teste", "gemini-3.8-flash")
		if _, err := c.Gerar(context.Background(), "i", "p"); !errors.Is(err, quer) {
			t.Errorf("status %d: erro %v, queria %v", status, err, quer)
		}
		srv.Close()
	}
}

func TestConferir(t *testing.T) {
	onibus := []string{"8000-10", "875A-10"}
	trilho := []string{"L1", "Linha 4-Amarela"}
	ok := "1. Pegue o 8000-10 e depois o 875a-10. 2. Desça e pegue a Linha 1-Azul ou a linha 4."
	if fora := Conferir(ok, onibus, trilho); len(fora) != 0 {
		t.Errorf("texto certo foi recusado: %v", fora)
	}
	ruim := "Pegue o 8000-10, depois o 6450-10 e a Linha 3-Vermelha."
	fora := Conferir(ruim, onibus, trilho)
	if len(fora) != 2 || fora[0] != "6450-10" || !strings.EqualFold(fora[1], "Linha 3") {
		t.Errorf("deveria apontar 6450-10 e Linha 3: %v", fora)
	}
}

// geminiComFalhas lista os mesmos modelos do geminiFalso, mas cada modelo em
// falhas responde com aquele status (0: trava até o pedido ser cancelado).
// Devolve os modelos pedidos, em ordem.
func geminiComFalhas(t *testing.T, falhas map[string]int) (*httptest.Server, func() []string) {
	var mu sync.Mutex
	var pedidos []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Write([]byte(listaModelos))
			return
		}
		m := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/models/"), ":generateContent")
		mu.Lock()
		pedidos = append(pedidos, m)
		mu.Unlock()
		status, falha := falhas[m]
		switch {
		case falha && status == 0:
			// Lê o corpo primeiro: só então o servidor percebe o cliente
			// desistindo e cancela r.Context().
			io.Copy(io.Discard, r.Body)
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
		case falha:
			w.WriteHeader(status)
			w.Write([]byte(`{"error":{"message":"This model is currently experiencing high demand.","status":"UNAVAILABLE"}}`))
		default:
			w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"ok de ` + m + `"}]},"finishReason":"STOP"}]}`))
		}
	}))
	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), pedidos...)
	}
}

func TestModeloSobrecarregadoPassaParaOProximo(t *testing.T) {
	srv, pedidos := geminiComFalhas(t, map[string]int{"gemini-3.8-flash": http.StatusServiceUnavailable})
	defer srv.Close()
	c := Novo(srv.URL, "chave-teste", "")
	texto, err := c.Gerar(context.Background(), "i", "p")
	if err != nil {
		t.Fatal(err)
	}
	if texto != "ok de gemini-3.5-flash" || c.Modelo() != "gemini-3.5-flash" {
		t.Errorf("texto %q, modelo %q", texto, c.Modelo())
	}
	// O sobrecarregado descansa: o pedido seguinte vai direto ao outro.
	if _, err := c.Gerar(context.Background(), "i", "p"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(pedidos(), " "); got != "gemini-3.8-flash gemini-3.5-flash gemini-3.5-flash" {
		t.Errorf("pedidos: %s", got)
	}
}

func TestModeloTravadoPassaParaOProximo(t *testing.T) {
	srv, _ := geminiComFalhas(t, map[string]int{"gemini-3.8-flash": 0})
	defer srv.Close()
	c := Novo(srv.URL, "chave-teste", "")
	c.reforcoApos = 200 * time.Millisecond
	inicio := time.Now()
	texto, err := c.Gerar(context.Background(), "i", "p")
	if err != nil {
		t.Fatal(err)
	}
	if texto != "ok de gemini-3.5-flash" {
		t.Errorf("texto %q", texto)
	}
	if d := time.Since(inicio); d > 2*time.Second {
		t.Errorf("demorou %v", d)
	}
}

func TestTodosSobrecarregados(t *testing.T) {
	srv, pedidos := geminiComFalhas(t, map[string]int{
		"gemini-3.8-flash":      http.StatusServiceUnavailable,
		"gemini-3.5-flash":      http.StatusInternalServerError,
		"gemini-3.9-flash-lite": http.StatusServiceUnavailable,
	})
	defer srv.Close()
	c := Novo(srv.URL, "chave-teste", "")
	if _, err := c.Gerar(context.Background(), "i", "p"); !errors.Is(err, ErrSobrecarga) {
		t.Errorf("erro %v, queria ErrSobrecarga", err)
	}
	if n := len(pedidos()); n != 3 {
		t.Errorf("%d pedidos, queria 3 (um por modelo)", n)
	}
}

func TestChaveRecusadaNaoTentaOutroModelo(t *testing.T) {
	srv, pedidos := geminiComFalhas(t, map[string]int{"gemini-3.8-flash": http.StatusForbidden})
	defer srv.Close()
	c := Novo(srv.URL, "chave-teste", "")
	if _, err := c.Gerar(context.Background(), "i", "p"); !errors.Is(err, ErrChave) {
		t.Errorf("erro %v, queria ErrChave", err)
	}
	if n := len(pedidos()); n != 1 {
		t.Errorf("%d pedidos, queria 1", n)
	}
}

func TestRespostaCortadaNaoServe(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"1. Caminhe até o ponto.\n\n2."}]},"finishReason":"MAX_TOKENS"}],
			"usageMetadata":{"candidatesTokenCount":20,"thoughtsTokenCount":780}}`))
	}))
	defer srv.Close()
	c := Novo(srv.URL, "chave-teste", "gemini-3.8-flash")
	texto, err := c.Gerar(context.Background(), "i", "p")
	if !errors.Is(err, ErrCortada) || texto != "" {
		t.Fatalf("texto %q, erro %v: resposta pela metade não pode ser servida", texto, err)
	}
	if !strings.Contains(err.Error(), "MAX_TOKENS") || !strings.Contains(err.Error(), "780") {
		t.Errorf("erro sem motivo e tokens de raciocínio: %v", err)
	}
}

// pensamentoPedido lê o nível de raciocínio pedido no corpo ("" se não veio).
func pensamentoPedido(r *http.Request) string {
	var corpo struct {
		Config struct {
			Pensar *struct {
				Nivel string `json:"thinkingLevel"`
			} `json:"thinkingConfig"`
		} `json:"generationConfig"`
	}
	json.NewDecoder(r.Body).Decode(&corpo)
	if corpo.Config.Pensar == nil {
		return ""
	}
	return corpo.Config.Pensar.Nivel
}

func TestPedePoucoRaciocinio(t *testing.T) {
	var nivel string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nivel = pensamentoPedido(r)
		w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"ok"}]},"finishReason":"STOP"}]}`))
	}))
	defer srv.Close()
	c := Novo(srv.URL, "chave-teste", "gemini-3.8-flash")
	if _, err := c.Gerar(context.Background(), "i", "p"); err != nil {
		t.Fatal(err)
	}
	if nivel != "low" {
		t.Errorf("thinkingLevel %q, queria low (rápido e sem gastar o limite de tokens)", nivel)
	}
}

func TestModeloSemNivelDeRaciocinioPedeDeNovoSem(t *testing.T) {
	var niveis []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := pensamentoPedido(r)
		niveis = append(niveis, n)
		if n != "" {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":{"code":400,"message":"Thinking level is not supported for this model.","status":"INVALID_ARGUMENT"}}`))
			return
		}
		w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"ok sem nível"}]},"finishReason":"STOP"}]}`))
	}))
	defer srv.Close()
	c := Novo(srv.URL, "chave-teste", "gemini-2.5-flash")
	texto, err := c.Gerar(context.Background(), "i", "p")
	if err != nil || texto != "ok sem nível" {
		t.Fatalf("texto %q, erro %v", texto, err)
	}
	if len(niveis) != 2 || niveis[0] != "low" || niveis[1] != "" {
		t.Errorf("pedidos com nível %q, queria [low, sem nível]", niveis)
	}
}
