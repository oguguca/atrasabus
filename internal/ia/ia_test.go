package ia

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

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
			w.Write([]byte(`{"models":[
				{"name":"models/gemini-3.5-flash","supportedGenerationMethods":["generateContent"]},
				{"name":"models/gemini-3.8-flash","supportedGenerationMethods":["generateContent"]},
				{"name":"models/gemini-3.9-flash-lite","supportedGenerationMethods":["generateContent"]},
				{"name":"models/gemini-4.0-flash-preview","supportedGenerationMethods":["generateContent"]},
				{"name":"models/gemini-embedding-2","supportedGenerationMethods":["embedContent"]}]}`))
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
