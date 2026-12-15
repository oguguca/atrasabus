// Package lugares transforma o que a pessoa digita ("Parque Ibirapuera",
// "Rua Augusta 500") em coordenadas, usando o Nominatim (OpenStreetMap).
//
// O Nominatim público é gratuito, mas pede: no máximo 1 pedido por segundo,
// um User-Agent que identifique o programa e nada de autocompletar a cada
// tecla. Por isso: fila de 1 pedido/s, cache e busca só quando a pessoa
// confirma o texto.
package lugares

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// URLPadrao é o Nominatim público.
const URLPadrao = "https://nominatim.openstreetmap.org"

// Retângulo da Grande São Paulo (oeste, norte, leste, sul), para não achar
// uma "Rua Augusta" de outra cidade.
const caixaSP = "-47.10,-23.25,-46.10,-24.05"

const (
	maximoTexto   = 120
	maximoResult  = 6
	validadeCache = 24 * time.Hour
	intervalo     = 1100 * time.Millisecond

	metrosPorGrau = 111_320.0
	raioRepetido  = 300.0
)

// ErrTextoInvalido indica busca vazia ou longa demais.
var ErrTextoInvalido = errors.New("lugares: escreva de 3 a 120 letras")

// Lugar é um resultado da busca.
type Lugar struct {
	Nome     string  `json:"nome"`
	Endereco string  `json:"endereco"`
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
}

// Buscador consulta o Nominatim respeitando o limite de uso.
type Buscador struct {
	base      string
	userAgent string
	http      *http.Client

	fila   sync.Mutex // um pedido por vez, espaçados por intervalo
	ultimo time.Time

	mu    sync.Mutex
	cache map[string]itemCache
}

type itemCache struct {
	lugares []Lugar
	ate     time.Time
}

// Novo cria um Buscador. userAgent identifica o programa para o Nominatim.
func Novo(base, userAgent string) *Buscador {
	return &Buscador{
		base:      strings.TrimRight(base, "/"),
		userAgent: userAgent,
		http:      &http.Client{Timeout: 10 * time.Second},
		cache:     make(map[string]itemCache),
	}
}

// Buscar procura lugares na Grande São Paulo.
func (b *Buscador) Buscar(ctx context.Context, texto string) ([]Lugar, error) {
	texto = strings.Join(strings.Fields(texto), " ")
	if n := len([]rune(texto)); n < 3 || n > maximoTexto {
		return nil, ErrTextoInvalido
	}
	chave := strings.ToLower(texto)

	b.mu.Lock()
	if c, ok := b.cache[chave]; ok && time.Now().Before(c.ate) {
		b.mu.Unlock()
		return c.lugares, nil
	}
	b.mu.Unlock()

	if err := b.esperarVez(ctx); err != nil {
		return nil, err
	}
	defer b.fila.Unlock()

	lugares, err := b.pedir(ctx, texto)
	if err != nil {
		return nil, err
	}
	b.mu.Lock()
	if len(b.cache) > 2000 {
		b.cache = make(map[string]itemCache) // simples: zera quando enche
	}
	b.cache[chave] = itemCache{lugares: lugares, ate: time.Now().Add(validadeCache)}
	b.mu.Unlock()
	return lugares, nil
}

// esperarVez pega a fila e espera o intervalo desde o último pedido. Quem
// chama libera b.fila depois do pedido.
func (b *Buscador) esperarVez(ctx context.Context) error {
	b.fila.Lock()
	if espera := intervalo - time.Since(b.ultimo); espera > 0 {
		select {
		case <-time.After(espera):
		case <-ctx.Done():
			b.fila.Unlock()
			return ctx.Err()
		}
	}
	b.ultimo = time.Now()
	return nil
}

type resultadoNominatim struct {
	Nome        string `json:"name"`
	DisplayName string `json:"display_name"`
	Lat         string `json:"lat"`
	Lon         string `json:"lon"`
}

func (b *Buscador) pedir(ctx context.Context, texto string) ([]Lugar, error) {
	q := url.Values{
		"q":               {texto},
		"format":          {"jsonv2"},
		"limit":           {strconv.Itoa(maximoResult)},
		"countrycodes":    {"br"},
		"viewbox":         {caixaSP},
		"bounded":         {"1"},
		"accept-language": {"pt-BR"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.base+"/search?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", b.userAgent)
	resp, err := b.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("lugares: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("lugares: Nominatim respondeu %d", resp.StatusCode)
	}
	var rs []resultadoNominatim
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&rs); err != nil {
		return nil, fmt.Errorf("lugares: resposta inválida: %w", err)
	}
	lugares := make([]Lugar, 0, len(rs))
	for _, r := range rs {
		lat, err1 := strconv.ParseFloat(r.Lat, 64)
		lon, err2 := strconv.ParseFloat(r.Lon, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		nome, endereco := separar(r.Nome, r.DisplayName)
		l := Lugar{Nome: nome, Endereco: endereco, Lat: lat, Lon: lon}
		if repetido(lugares, l) {
			continue
		}
		lugares = append(lugares, l)
	}
	return lugares, nil
}

// repetido diz se já há um lugar de mesmo nome a menos de raioRepetido
// metros. O Nominatim às vezes devolve a estação e o prédio dela como dois
// resultados iguais na tela.
func repetido(lugares []Lugar, l Lugar) bool {
	for _, o := range lugares {
		if !strings.EqualFold(o.Nome, l.Nome) {
			continue
		}
		// Conta plana: nessa distância a curvatura da Terra não importa.
		dy := (o.Lat - l.Lat) * metrosPorGrau
		dx := (o.Lon - l.Lon) * metrosPorGrau * math.Cos(l.Lat*math.Pi/180)
		if dx*dx+dy*dy < raioRepetido*raioRepetido {
			return true
		}
	}
	return false
}

// separar tira do display_name do Nominatim o nome e um endereço curto
// (sem "Região Imediata...", "Brasil", CEP etc.).
func separar(nome, completo string) (string, string) {
	var partes []string
	vistas := make(map[string]bool)
	for _, p := range strings.Split(completo, ",") {
		p = strings.TrimSpace(p)
		cep := len(p) == 9 && p[5] == '-'
		if p == "" || p == "Brasil" || strings.HasPrefix(p, "Região ") || cep || vistas[p] {
			continue // "São Paulo" aparece duas vezes: cidade e estado
		}
		vistas[p] = true
		partes = append(partes, p)
	}
	if nome == "" && len(partes) > 0 {
		nome = partes[0]
	}
	if len(partes) > 0 && partes[0] == nome {
		partes = partes[1:]
	}
	if len(partes) > 3 {
		partes = partes[:3]
	}
	return nome, strings.Join(partes, ", ")
}
