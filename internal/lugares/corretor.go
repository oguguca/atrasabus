package lugares

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Corretor acerta erros de digitação na busca de lugares ("Ibiapuera" vira
// "Ibirapuera"). O Nominatim só acha o nome escrito certo; o corretor compara
// cada palavra com um dicionário de nomes reais da cidade (paradas, linhas e
// destinos do GTFS) e troca pela mais parecida. Roda aqui no servidor: o texto
// não vai para nenhum outro serviço.
type Corretor struct {
	palavras   []palavraConhecida
	conhecidas map[string]bool // chaves (sem acento, minúsculas)
}

type palavraConhecida struct {
	chave []rune // sem acento, minúscula: o que é comparado
	forma string // como aparece mais vezes nos nomes (com acento)
	vezes int
}

// tamanhoMinimo: palavras menores não são corrigidas. Com 3 letras, quase
// toda palavra fica a uma letra de outra ("Lux", "Luz", "Lua").
const tamanhoMinimo = 4

var letras = regexp.MustCompile(`\p{L}+`)

// NovoCorretor monta o dicionário a partir de nomes (paradas, linhas...).
func NovoCorretor(nomes []string) *Corretor {
	formas := make(map[string]map[string]int) // chave -> forma -> vezes
	for _, nome := range nomes {
		for _, p := range letras.FindAllString(nome, -1) {
			forma := strings.ToLower(p)
			k := chave(forma)
			if utf8.RuneCountInString(k) < tamanhoMinimo {
				continue
			}
			if formas[k] == nil {
				formas[k] = make(map[string]int)
			}
			formas[k][forma]++
		}
	}
	c := &Corretor{conhecidas: make(map[string]bool, len(formas))}
	for k, fs := range formas {
		p := palavraConhecida{chave: []rune(k)}
		for f, n := range fs {
			p.vezes += n
			if n > fs[p.forma] || (n == fs[p.forma] && f > p.forma) {
				p.forma = f
			}
		}
		c.palavras = append(c.palavras, p)
		c.conhecidas[k] = true
	}
	return c
}

// Corrigir devolve o texto com as palavras desconhecidas trocadas pela
// conhecida mais parecida (1 letra de diferença; 2 em palavras de 8 letras
// ou mais). Sem nada parecido, a palavra fica como está. Corretor nil devolve
// o texto igual.
func (c *Corretor) Corrigir(texto string) string {
	if c == nil {
		return texto
	}
	return letras.ReplaceAllStringFunc(texto, func(p string) string {
		k := chave(strings.ToLower(p))
		n := utf8.RuneCountInString(k)
		if n < tamanhoMinimo || c.conhecidas[k] {
			return p
		}
		limite := 1
		if n >= 8 {
			limite = 2
		}
		rk := []rune(k)
		var melhor *palavraConhecida
		melhorDist := limite + 1
		for i := range c.palavras {
			w := &c.palavras[i]
			if d := len(w.chave) - n; d > limite || -d > limite {
				continue
			}
			d := distancia(rk, w.chave, limite)
			if d < melhorDist || (d == melhorDist && melhor != nil && w.vezes > melhor.vezes) {
				melhor, melhorDist = w, d
			}
		}
		if melhor == nil {
			return p
		}
		return comMaiusculas(melhor.forma, p)
	})
}

// comMaiusculas escreve forma com as maiúsculas de modelo: tudo maiúsculo,
// só a primeira ou nenhuma.
func comMaiusculas(forma, modelo string) string {
	if strings.ToUpper(modelo) == modelo {
		return strings.ToUpper(forma)
	}
	if r, _ := utf8.DecodeRuneInString(modelo); unicode.IsUpper(r) {
		f, tam := utf8.DecodeRuneInString(forma)
		return string(unicode.ToUpper(f)) + forma[tam:]
	}
	return forma
}

var semAcento = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a",
	"é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "ì", "i", "î", "i", "ï", "i",
	"ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u",
	"ç", "c", "ñ", "n",
)

// chave tira os acentos de uma palavra já minúscula.
func chave(minuscula string) string { return semAcento.Replace(minuscula) }

// distancia conta letras trocadas, faltando, sobrando ou com vizinhas
// invertidas (Damerau-Levenshtein restrita). Para de contar acima de limite.
func distancia(a, b []rune, limite int) int {
	ant2 := make([]int, len(b)+1)
	ant := make([]int, len(b)+1)
	atual := make([]int, len(b)+1)
	for j := range ant {
		ant[j] = j
	}
	for i := 1; i <= len(a); i++ {
		atual[0] = i
		menor := atual[0]
		for j := 1; j <= len(b); j++ {
			custo := 1
			if a[i-1] == b[j-1] {
				custo = 0
			}
			v := min(ant[j]+1, atual[j-1]+1, ant[j-1]+custo)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				v = min(v, ant2[j-2]+1)
			}
			atual[j] = v
			menor = min(menor, v)
		}
		if menor > limite {
			return limite + 1
		}
		ant2, ant, atual = ant, atual, ant2
	}
	return ant[len(b)]
}
