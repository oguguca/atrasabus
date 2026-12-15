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
	// ErrSobrecarga indica que o Gemini falhou do lado dele (5xx), em geral
	// por excesso de pedidos naquele modelo. Passa sozinho.
	ErrSobrecarga = errors.New("ia: o Gemini está sobrecarregado agora")
	// ErrCortada indica que o Gemini parou antes de terminar o texto (por
	// exemplo, acabou o limite de tokens). Texto pela metade não é servido.
	ErrCortada = errors.New("ia: o Gemini parou no meio da resposta")

	errRecusado = errors.New("ia: pedido recusado")
)

const (
	// maxTentativas é quantos modelos Gerar tenta antes de desistir.
	maxTentativas = 3
	// descanso é por quanto tempo um modelo que falhou vai para o fim da fila.
	descanso = time.Minute
	// nivelRaciocinio: os Flash novos "pensam" em nível médio por padrão, o
	// que demora e gasta o limite de tokens antes do texto. Explicar uma rota
	// pronta não precisa disso. "low" é o menor nível que todos os Flash aceitam.
	nivelRaciocinio = "low"
	// maxTokens cobre o raciocínio e o texto juntos.
	maxTokens = 2048
)

// Cliente fala com a API do Gemini.
type Cliente struct {
	base        string
	chave       string
	http        *http.Client
	fixo        string        // modelo pedido (GEMINI_MODELO); vazio: escolhe sozinho
	reforcoApos time.Duration // sem resposta até aí, o próximo modelo começa junto

	mu         sync.Mutex
	lista      []string             // modelos da chave, do preferido ao último
	usado      string               // último modelo que respondeu
	cansadoAte map[string]time.Time // modelo que falhou fica no fim da fila até essa hora
	semNivel   map[string]bool      // modelos que recusaram nivelRaciocinio
}

// Novo cria o cliente. Com modelo vazio, usa o Gemini Flash mais novo que a
// chave puder usar (os nomes mudam com frequência; assim não quebra) e, se
// ele estiver sobrecarregado, o próximo.
func Novo(base, chave, modelo string) *Cliente {
	return &Cliente{
		base:        strings.TrimRight(base, "/"),
		chave:       chave,
		fixo:        strings.TrimPrefix(modelo, "models/"),
		reforcoApos: 6 * time.Second,
		http:        &http.Client{Timeout: 40 * time.Second},
		cansadoAte:  make(map[string]time.Time),
		semNivel:    make(map[string]bool),
	}
}

// Modelo devolve o último modelo que respondeu (antes disso, o fixo ou vazio).
func (c *Cliente) Modelo() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.usado != "" {
		return c.usado
	}
	return c.fixo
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
		return fmt.Errorf("%w (400): %s", errRecusado, resumo(b))
	case resp.StatusCode == http.StatusTooManyRequests:
		return ErrLimite
	case resp.StatusCode >= 500:
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("%w (%d): %s", ErrSobrecarga, resp.StatusCode, resumo(b))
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

// modelos devolve os modelos a tentar, do preferido ao último: o Flash
// estável mais novo (sem "preview", "exp" etc.), os Flash mais antigos e por
// fim os Flash-Lite. A lista é pedida ao Gemini uma vez só. Quem falhou no
// último minuto vai para o fim.
func (c *Cliente) modelos(ctx context.Context) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fixo != "" {
		return []string{c.fixo}, nil
	}
	if c.lista == nil {
		lista, err := c.listarFlash(ctx)
		if err != nil {
			return nil, err
		}
		c.lista = lista
	}
	agora := time.Now()
	var prontos, cansados []string
	for _, m := range c.lista {
		if agora.Before(c.cansadoAte[m]) {
			cansados = append(cansados, m)
		} else {
			prontos = append(prontos, m)
		}
	}
	return append(prontos, cansados...), nil
}

// listarFlash pede ao Gemini os modelos Flash que a chave pode usar.
func (c *Cliente) listarFlash(ctx context.Context) ([]string, error) {
	var lista struct {
		Modelos []struct {
			Nome    string   `json:"name"`
			Metodos []string `json:"supportedGenerationMethods"`
		} `json:"models"`
	}
	if err := c.pedir(ctx, http.MethodGet, "/models?pageSize=1000", nil, &lista); err != nil {
		return nil, err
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
		return nil, ErrSemModelo
	}
	sort.Slice(cs, func(i, j int) bool {
		if cs[i].lite != cs[j].lite {
			return !cs[i].lite
		}
		return cs[i].versao > cs[j].versao
	})
	nomes := make([]string, len(cs))
	for i, m := range cs {
		nomes[i] = m.nome
	}
	return nomes, nil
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
//
// Começa pelo modelo preferido. Se ele falhar (sobrecarga, cota, texto
// cortado...), passa na hora para o próximo; se só demorar, depois de
// reforcoApos o próximo começa junto e vale a primeira resposta boa. Assim um
// modelo travado não gasta todo o tempo de quem espera.
func (c *Cliente) Gerar(ctx context.Context, instrucao, pedido string) (string, error) {
	modelos, err := c.modelos(ctx)
	if err != nil {
		return "", err
	}
	if len(modelos) > maxTentativas {
		modelos = modelos[:maxTentativas]
	}
	ctx, cancelar := context.WithCancel(ctx)
	defer cancelar() // quem ainda estiver esperando desiste

	type resultado struct {
		modelo, texto string
		err           error
	}
	respostas := make(chan resultado, len(modelos))
	proximo, emCurso := 0, 0
	iniciar := func() bool {
		if proximo == len(modelos) {
			return false
		}
		m := modelos[proximo]
		proximo++
		emCurso++
		go func() {
			texto, err := c.tentar(ctx, m, instrucao, pedido)
			respostas <- resultado{m, texto, err}
		}()
		return true
	}
	iniciar()
	reforco := time.NewTimer(c.reforcoApos)
	defer reforco.Stop()

	var erros []error
	for emCurso > 0 {
		select {
		case r := <-respostas:
			emCurso--
			if r.err == nil {
				c.mu.Lock()
				c.usado = r.modelo
				c.mu.Unlock()
				return r.texto, nil
			}
			erros = append(erros, fmt.Errorf("%s: %w", r.modelo, r.err))
			// Chave recusada vale para todos os modelos; tempo esgotado, idem.
			if errors.Is(r.err, ErrChave) || ctx.Err() != nil {
				return "", errors.Join(erros...)
			}
			c.mu.Lock()
			c.cansadoAte[r.modelo] = time.Now().Add(descanso)
			c.mu.Unlock()
			iniciar()
		case <-reforco.C:
			if iniciar() {
				reforco.Reset(c.reforcoApos)
			}
		}
	}
	return "", errors.Join(erros...)
}

// tentar pede a um modelo com pouco raciocínio. Se o modelo não aceitar o
// nível de raciocínio, pede de novo sem ele e lembra disso.
func (c *Cliente) tentar(ctx context.Context, modelo, instrucao, pedido string) (string, error) {
	c.mu.Lock()
	nivel := nivelRaciocinio
	if c.semNivel[modelo] {
		nivel = ""
	}
	c.mu.Unlock()
	texto, err := c.gerarCom(ctx, modelo, instrucao, pedido, nivel)
	if nivel != "" && errors.Is(err, errRecusado) && strings.Contains(strings.ToLower(err.Error()), "think") {
		c.mu.Lock()
		c.semNivel[modelo] = true
		c.mu.Unlock()
		return c.gerarCom(ctx, modelo, instrucao, pedido, "")
	}
	return texto, err
}

// gerarCom faz um pedido a um modelo. nivel vazio: sem thinkingConfig.
func (c *Cliente) gerarCom(ctx context.Context, modelo, instrucao, pedido, nivel string) (string, error) {
	type parte struct {
		Texto string `json:"text"`
	}
	type conteudo struct {
		Papel  string  `json:"role,omitempty"`
		Partes []parte `json:"parts"`
	}
	config := map[string]any{"temperature": 0.2, "maxOutputTokens": maxTokens}
	if nivel != "" {
		config["thinkingConfig"] = map[string]string{"thinkingLevel": nivel}
	}
	corpo := map[string]any{
		"systemInstruction": conteudo{Partes: []parte{{instrucao}}},
		"contents":          []conteudo{{Papel: "user", Partes: []parte{{pedido}}}},
		"generationConfig":  config,
	}
	var resp struct {
		Candidatos []struct {
			Conteudo conteudo `json:"content"`
			Motivo   string   `json:"finishReason"`
		} `json:"candidates"`
		Uso struct {
			Resposta   int `json:"candidatesTokenCount"`
			Raciocinio int `json:"thoughtsTokenCount"`
		} `json:"usageMetadata"`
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
	motivo := resp.Candidatos[0].Motivo
	if motivo != "STOP" {
		return "", fmt.Errorf("%w (%s; %d tokens de texto, %d de raciocínio)",
			ErrCortada, motivo, resp.Uso.Resposta, resp.Uso.Raciocinio)
	}
	if texto == "" {
		return "", errors.New("ia: resposta vazia")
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
