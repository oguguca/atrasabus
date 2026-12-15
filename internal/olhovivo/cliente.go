// Package olhovivo é um cliente mínimo para a API Olho Vivo da SPTrans.
//
// A API usa autenticação por sessão: POST /Login/Autenticar?token=... devolve
// "true" ou "false" e, em caso de sucesso, um cookie (apiCredentials) que deve
// acompanhar as chamadas seguintes. O cookie expira; quando isso acontece a API
// responde 401 e o cliente refaz o login automaticamente uma vez.
package olhovivo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// BaseURLPadrao é o endereço da versão 2.1 da API.
const BaseURLPadrao = "http://api.olhovivo.sptrans.com.br/v2.1"

// Limites de leitura do corpo da resposta, para não estourar memória se a API
// devolver algo inesperado.
const (
	limiteCorpoLogin    = 1 << 10  // 1 KiB: a resposta é "true" ou "false"
	limiteCorpoPosicoes = 64 << 20 // 64 MiB: a frota inteira cabe com folga
	limiteCorpoConsulta = 4 << 20  // 4 MiB: paradas de uma linha, previsão de uma parada
)

// ErrTokenRecusado indica que a API respondeu "false" ao login: o token é
// inválido ou ainda não foi ativado. Tentar de novo não resolve.
var ErrTokenRecusado = errors.New("olhovivo: token recusado pela API (resposta false)")

// errNaoAutorizado indica 401: a sessão expirou ou nunca existiu.
var errNaoAutorizado = errors.New("olhovivo: não autorizado (401)")

// ErroStatus é devolvido quando a API responde com um status HTTP inesperado.
type ErroStatus struct {
	Rota   string
	Status int
}

func (e *ErroStatus) Error() string {
	return fmt.Sprintf("olhovivo: %s respondeu status %d", e.Rota, e.Status)
}

// Cliente conversa com a API Olho Vivo. É seguro usar o mesmo Cliente em
// várias goroutines.
type Cliente struct {
	baseURL string
	token   string
	http    *http.Client
}

// NovoCliente cria um cliente com cookie jar (para guardar a sessão) e timeout
// por requisição.
func NovoCliente(baseURL, token string, timeout time.Duration) (*Cliente, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, fmt.Errorf("criando cookie jar: %w", err)
	}
	return &Cliente{
		baseURL: strings.TrimRight(baseURL, "/"),
		token:   token,
		http:    &http.Client{Timeout: timeout, Jar: jar},
	}, nil
}

// Autenticar faz login e guarda o cookie de sessão no jar.
func (c *Cliente) Autenticar(ctx context.Context) error {
	endereco := c.baseURL + "/Login/Autenticar?token=" + url.QueryEscape(c.token)

	// Corpo nil: o Go envia "Content-Length: 0", que a API exige em POST.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endereco, nil)
	if err != nil {
		return fmt.Errorf("montando login: %w", c.semToken(err))
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("login: %w", c.semToken(err))
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return &ErroStatus{Rota: "/Login/Autenticar", Status: resp.StatusCode}
	}

	corpo, err := io.ReadAll(io.LimitReader(resp.Body, limiteCorpoLogin))
	if err != nil {
		return fmt.Errorf("lendo resposta do login: %w", err)
	}

	if strings.TrimSpace(string(corpo)) != "true" {
		return ErrTokenRecusado
	}
	return nil
}

// Posicoes devolve o JSON bruto de GET /Posicao (posição de toda a frota).
// Se a sessão tiver expirado, refaz o login uma vez e tenta de novo.
func (c *Cliente) Posicoes(ctx context.Context) ([]byte, error) {
	return c.getComRelogin(ctx, "/Posicao", limiteCorpoPosicoes)
}

// ParadasPorLinha devolve as paradas que a SPTrans informa para uma linha
// (código cl, que já inclui o sentido). A API não devolve todas as paradas
// da linha, só parte delas; a lista completa está no GTFS.
func (c *Cliente) ParadasPorLinha(ctx context.Context, codigoLinha int) ([]Parada, error) {
	rota := "/Parada/BuscarParadasPorLinha?codigoLinha=" + strconv.Itoa(codigoLinha)
	corpo, err := c.getComRelogin(ctx, rota, limiteCorpoConsulta)
	if err != nil {
		return nil, err
	}
	var ps []Parada
	if err := json.Unmarshal(corpo, &ps); err != nil {
		return nil, fmt.Errorf("decodificando %s: %w", rota, err)
	}
	return ps, nil
}

// PrevisaoParada devolve a previsão de chegada da SPTrans para uma parada.
func (c *Cliente) PrevisaoParada(ctx context.Context, codigoParada int) (*Previsao, error) {
	rota := "/Previsao/Parada?codigoParada=" + strconv.Itoa(codigoParada)
	corpo, err := c.getComRelogin(ctx, rota, limiteCorpoConsulta)
	if err != nil {
		return nil, err
	}
	var p Previsao
	if err := json.Unmarshal(corpo, &p); err != nil {
		return nil, fmt.Errorf("decodificando %s: %w", rota, err)
	}
	return &p, nil
}

func (c *Cliente) getComRelogin(ctx context.Context, rota string, limite int64) ([]byte, error) {
	corpo, err := c.get(ctx, rota, limite)
	if !errors.Is(err, errNaoAutorizado) {
		return corpo, err
	}
	if err := c.Autenticar(ctx); err != nil {
		return nil, fmt.Errorf("relogin após 401: %w", err)
	}
	return c.get(ctx, rota, limite)
}

func (c *Cliente) get(ctx context.Context, rota string, limite int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+rota, nil)
	if err != nil {
		return nil, fmt.Errorf("montando %s: %w", rota, err)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", rota, err)
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return nil, errNaoAutorizado
	case resp.StatusCode != http.StatusOK:
		return nil, &ErroStatus{Rota: rota, Status: resp.StatusCode}
	}

	corpo, err := io.ReadAll(io.LimitReader(resp.Body, limite))
	if err != nil {
		return nil, fmt.Errorf("lendo %s: %w", rota, err)
	}
	return corpo, nil
}

// semToken remove o token da URL guardada em erros de rede. Sem isso, a
// mensagem de erro (que vai para o log) conteria o token em texto puro.
func (c *Cliente) semToken(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		ue.URL = strings.ReplaceAll(ue.URL, url.QueryEscape(c.token), "REDACTED")
	}
	return err
}
