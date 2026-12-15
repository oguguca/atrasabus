package ia

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/oguguca/atrasabus/internal/rota"
)

// Gerador é quem escreve o texto (o Cliente do Gemini; nos testes, um falso).
type Gerador interface {
	Gerar(ctx context.Context, instrucao, pedido string) (string, error)
}

// ErrInventou indica que a IA citou algo que não está na rota; a explicação
// foi jogada fora.
var ErrInventou = errors.New("ia: a explicação citou linha que não está na rota")

const instrucao = `Você ajuda pessoas a andar de transporte público em São Paulo.
Você recebe uma rota JÁ CALCULADA com os dados oficiais (GTFS) em JSON e explica essa rota.

Regras:
- Use somente o que está no JSON. Não cite nenhuma linha, estação, parada, rua ou horário que não esteja nele.
- Não sugira outra rota, tarifa, integração, aplicativo ou dica que não venha do JSON.
- Para cada condução: diga o número ou nome da linha exatamente como no JSON, o sentido (campo "sentido"), onde subir, onde descer e quantas paradas são.
- Para cada caminhada: diga mais ou menos quantos minutos e metros.
- Termine com o horário previsto de chegada.
- Português do Brasil, frases curtas, tom de alguém que conhece a cidade explicando para um amigo.
- Passos numerados (1., 2., 3.). Sem emojis, sem títulos, sem negrito.
- Os horários são da tabela oficial e podem mudar com o trânsito: diga isso em uma frase curta no final.`

type passo struct {
	Tipo    string `json:"tipo"`
	Linha   string `json:"linha,omitempty"`
	NomeLin string `json:"nome_da_linha,omitempty"`
	Sentido string `json:"sentido,omitempty"`
	De      string `json:"de"`
	Para    string `json:"para"`
	Sai     string `json:"sai_as"`
	Chega   string `json:"chega_as"`
	Paradas int    `json:"paradas,omitempty"`
	Metros  int    `json:"metros,omitempty"`
	Minutos int    `json:"minutos"`
}

var nomesModo = map[string]string{
	"a_pe": "a pé", "onibus": "ônibus", "metro": "metrô", "trem": "trem (CPTM)", "outro": "condução",
}

// Explicar pede à IA a explicação da opção e confere o resultado.
func Explicar(ctx context.Context, g Gerador, destino string, op rota.Opcao) (string, error) {
	var passos []passo
	var onibus, trilho []string
	for _, t := range op.Trechos {
		p := passo{
			Tipo: nomesModo[t.Modo], De: t.De.Nome, Para: t.Para.Nome,
			Sai: t.Saida.Format("15:04"), Chega: t.Chegada.Format("15:04"),
			Paradas: t.Paradas, Metros: t.Metros,
			Minutos: int(t.Chegada.Sub(t.Saida).Minutes() + 0.5),
		}
		if p.Tipo == "" {
			p.Tipo = "condução"
		}
		if t.Linha != nil {
			p.Linha, p.NomeLin, p.Sentido = t.Linha.Codigo, t.Linha.Nome, t.Linha.Destino
			if t.Modo == "onibus" {
				onibus = append(onibus, t.Linha.Codigo)
			} else {
				trilho = append(trilho, t.Linha.Codigo, t.Linha.Nome)
			}
		}
		if t.De.Nome == "Você" {
			p.De = "onde a pessoa está agora"
		}
		if t.Para.Nome == "Destino" {
			p.Para = destino
		}
		passos = append(passos, p)
	}
	dados, err := json.MarshalIndent(map[string]any{
		"destino":           destino,
		"saida":             op.Saida.Format("15:04"),
		"chegada_prevista":  op.Chegada.Format("15:04"),
		"minutos_no_total":  op.Minutos,
		"caminhada_total_m": op.CaminhadaM,
		"passos":            passos,
	}, "", "  ")
	if err != nil {
		return "", err
	}
	pedido := fmt.Sprintf("Explique esta rota até %s:\n%s", destino, dados)

	texto, err := g.Gerar(ctx, instrucao, pedido)
	if err != nil {
		return "", err
	}
	if fora := Conferir(texto, onibus, trilho); len(fora) > 0 {
		return "", fmt.Errorf("%w: %s", ErrInventou, strings.Join(fora, ", "))
	}
	return texto, nil
}
