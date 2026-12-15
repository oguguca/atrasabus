// Package ia pede ao Gemini (Google) para explicar em português simples uma
// rota que já foi calculada com dados oficiais.
//
// A IA não decide a rota: ela só reescreve o que recebe. Mesmo assim, modelo
// de linguagem pode inventar. Por isso Conferir olha o texto devolvido e
// recusa a explicação se ela citar alguma linha que não está na rota.
package ia

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// URLPadrao é a API do Gemini.
const URLPadrao = "https://generativelanguage.googleapis.com/v1beta"

var (
	// ErrChave indica chave recusada (inválida ou sem permissão).
	ErrChave = errors.New("ia: a chave do Gemini foi recusada")
	// ErrLimite indica que a cota gratuita acabou por agora.
	ErrLimite = errors.New("ia: limite de uso do Gemini atingido; tente daqui a pouco")
	// ErrSemModelo indica que nenhum modelo "flash" está disponível para a chave.
	ErrSemModelo = errors.New("ia: nenhum modelo Gemini Flash disponível para esta chave")
)

// Cliente fala com a API do Gemini.
type Cliente struct {
	base   string
	chave  string
	http   *http.Client
	modelo string // vazio: escolhe sozinho na primeira chamada

	mu sync.Mutex
}

// Novo cria o cliente. Com modelo vazio, usa o Gemini Flash mais novo que a
// chave puder usar (os nomes mudam com frequência; assim não quebra).
func Novo(base, chave, modelo string) *Cliente {
	return &Cliente{
		base:   strings.TrimRight(base, "/"),
		chave:  chave,
		modelo: strings.TrimPrefix(modelo, "models/"),
		http:   &http.Client{Timeout: 40 * time.Second},
	}
}

// Modelo devolve o modelo em uso (vazio antes da primeira chamada).
func (c *Cliente) Modelo() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.modelo
}

func (c *Cliente) pedir(ctx context.Context, metodo, rota string, corpo any, resposta any) error {
	var leitor io.Reader
	if corpo != nil {
		b, err := json.Marshal(corpo)
		if err != nil {
			return err
		}
		leitor = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, metodo, c.base+rota, leitor)
	if err != nil {
		return err
	}
	// A chave vai no cabeçalho, não na URL: assim não aparece em log de erro.
	req.Header.Set("x-goog-api-key", c.chave)
	if corpo != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("ia: %w", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusForbidden:
		return ErrChave
	case resp.StatusCode == http.StatusBadRequest:
		// O Gemini responde 400 para chave inválida ("API_KEY_INVALID").
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if bytes.Contains(b, []byte("API_KEY_INVALID")) || bytes.Contains(b, []byte("API key not valid")) {
			return ErrChave
		}
		return fmt.Errorf("ia: pedido recusado (400): %s", resumo(b))
	case resp.StatusCode == http.StatusTooManyRequests:
		return ErrLimite
	case resp.StatusCode != http.StatusOK:
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("ia: Gemini respondeu %d: %s", resp.StatusCode, resumo(b))
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(resposta)
}

func resumo(b []byte) string {
	s := strings.Join(strings.Fields(string(b)), " ")
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}

var nomeFlash = regexp.MustCompile(`^gemini-(\d+(?:\.\d+)?)-flash(-lite)?$`)

// escolherModelo lista os modelos da chave e fica com o Flash estável mais
// novo (sem "preview", "exp" etc.); se não houver, o Flash-Lite mais novo.
func (c *Cliente) escolherModelo(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.modelo != "" {
		return c.modelo, nil
	}
	var lista struct {
		Modelos []struct {
			Nome    string   `json:"name"`
			Metodos []string `json:"supportedGenerationMethods"`
		} `json:"models"`
	}
	if err := c.pedir(ctx, http.MethodGet, "/models?pageSize=1000", nil, &lista); err != nil {
		return "", err
	}
	type candidato struct {
		nome   string
		versao float64
		lite   bool
	}
	var cs []candidato
	for _, m := range lista.Modelos {
		nome := strings.TrimPrefix(m.Nome, "models/")
		g := nomeFlash.FindStringSubmatch(nome)
		if g == nil || !contem(m.Metodos, "generateContent") {
			continue
		}
		v, _ := strconv.ParseFloat(g[1], 64)
		cs = append(cs, candidato{nome, v, g[2] != ""})
	}
	if len(cs) == 0 {
		return "", ErrSemModelo
	}
	sort.Slice(cs, func(i, j int) bool {
		if cs[i].lite != cs[j].lite {
			return !cs[i].lite
		}
		return cs[i].versao > cs[j].versao
	})
	c.modelo = cs[0].nome
	return c.modelo, nil
}

func contem(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// Gerar manda instrução e pedido e devolve o texto da resposta.
func (c *Cliente) Gerar(ctx context.Context, instrucao, pedido string) (string, error) {
	modelo, err := c.escolherModelo(ctx)
	if err != nil {
		return "", err
	}
	type parte struct {
		Texto string `json:"text"`
	}
	type conteudo struct {
		Papel  string  `json:"role,omitempty"`
		Partes []parte `json:"parts"`
	}
	corpo := map[string]any{
		"systemInstruction": conteudo{Partes: []parte{{instrucao}}},
		"contents":          []conteudo{{Papel: "user", Partes: []parte{{pedido}}}},
		"generationConfig":  map[string]any{"temperature": 0.2, "maxOutputTokens": 800},
	}
	var resp struct {
		Candidatos []struct {
			Conteudo conteudo `json:"content"`
			Motivo   string   `json:"finishReason"`
		} `json:"candidates"`
	}
	if err := c.pedir(ctx, http.MethodPost, "/models/"+modelo+":generateContent", corpo, &resp); err != nil {
		return "", err
	}
	if len(resp.Candidatos) == 0 {
		return "", errors.New("ia: o Gemini não devolveu resposta")
	}
	var b strings.Builder
	for _, p := range resp.Candidatos[0].Conteudo.Partes {
		b.WriteString(p.Texto)
	}
	texto := strings.TrimSpace(b.String())
	if texto == "" {
		return "", fmt.Errorf("ia: resposta vazia (%s)", resp.Candidatos[0].Motivo)
	}
	return texto, nil
}

var (
	codigoOnibus = regexp.MustCompile(`\b\d{3,4}[A-Z]?-\d{2}\b`)
	linhaNumero  = regexp.MustCompile(`(?i)\blinha\s+(\d{1,2})\b`)
	digitos      = regexp.MustCompile(`\d+`)
)

// Conferir devolve as linhas citadas no texto que não estão entre as
// permitidas. Vazio = texto confiável.
//   - Códigos de ônibus ("8000-10") têm que estar na lista.
//   - "Linha 4" (metrô/trem) tem que bater com o número de alguma linha
//     permitida que não seja de ônibus.
func Conferir(texto string, codigosOnibus, codigosTrilho []string) []string {
	permitidos := make(map[string]bool)
	for _, c := range codigosOnibus {
		permitidos[strings.ToUpper(c)] = true
	}
	numeros := make(map[string]bool)
	for _, c := range codigosTrilho {
		for _, d := range digitos.FindAllString(c, -1) {
			numeros[strings.TrimLeft(d, "0")] = true
		}
	}
	var fora []string
	for _, c := range codigoOnibus.FindAllString(texto, -1) {
		if !permitidos[strings.ToUpper(c)] {
			fora = append(fora, c)
		}
	}
	for _, m := range linhaNumero.FindAllStringSubmatch(texto, -1) {
		if !numeros[strings.TrimLeft(m[1], "0")] {
			fora = append(fora, m[0])
		}
	}
	return fora
}
