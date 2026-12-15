package olhovivo

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"
)

// Posicoes é a resposta de GET /Posicao.
//
// Os nomes curtos dos campos JSON vêm da documentação da API v2.1. O coletor
// guarda o JSON bruto, então um campo que falte aqui não se perde.
type Posicoes struct {
	Hora   string  `json:"hr"` // hora de geração da resposta, "HH:MM" (horário de SP)
	Linhas []Linha `json:"l"`
}

// Linha agrupa os veículos de uma linha em um sentido.
//
// Atenção: lt0 e lt1 não mudam com o sentido: lt0 é sempre o terminal
// principal e lt1 o secundário (conferido com /Linha/Buscar, campos tp e ts).
// Para saber para onde o ônibus vai, use Destino(). A regra foi medida nos
// dados reais, olhando para que lado os ônibus andam: sentido 1 vai para lt0,
// sentido 2 vai para lt1 (ex.: 875A-10 no sentido 1 sobe para Perdizes, no
// sentido 2 desce para o Aeroporto; 6200-10 no sentido 1 vai para o Terminal
// Bandeira e no 2 para Santo Amaro).
type Linha struct {
	Letreiro           string    `json:"c"`   // letreiro completo, ex.: "8000-10"
	Codigo             int       `json:"cl"`  // código interno da linha; muda com o sentido
	Sentido            int       `json:"sl"`  // 1 = indo para lt0, 2 = indo para lt1
	TerminalPrincipal  string    `json:"lt0"` // ponta "principal" da linha
	TerminalSecundario string    `json:"lt1"` // ponta "secundária" da linha
	QtdVeiculos        int       `json:"qv"`
	Veiculos           []Veiculo `json:"vs"`
}

// Destino devolve para onde os ônibus deste sentido estão indo.
func (l Linha) Destino() string { return destino(l.Sentido, l.TerminalPrincipal, l.TerminalSecundario) }

// Origem devolve de onde os ônibus deste sentido saíram.
func (l Linha) Origem() string {
	return destino(3-l.Sentido, l.TerminalPrincipal, l.TerminalSecundario)
}

func destino(sentido int, principal, secundario string) string {
	if sentido == 2 {
		return secundario
	}
	return principal
}

// Veiculo é a última posição conhecida de um ônibus.
type Veiculo struct {
	Prefixo   Prefixo   `json:"p"`  // número do carro
	Acessivel bool      `json:"a"`  // acessível a pessoas com deficiência
	Horario   time.Time `json:"ta"` // horário da posição (UTC, ISO 8601)
	Lat       float64   `json:"py"`
	Lon       float64   `json:"px"`
}

// Prefixo aceita tanto número quanto texto no JSON. A documentação não deixa
// claro qual dos dois a API envia, então o tipo tolera ambos.
type Prefixo string

// UnmarshalJSON implementa json.Unmarshaler.
func (p *Prefixo) UnmarshalJSON(dados []byte) error {
	dados = bytes.TrimSpace(dados)
	if len(dados) > 0 && dados[0] == '"' {
		var s string
		if err := json.Unmarshal(dados, &s); err != nil {
			return err
		}
		*p = Prefixo(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(dados, &n); err != nil {
		return fmt.Errorf("prefixo inválido %s: %w", dados, err)
	}
	*p = Prefixo(n.String())
	return nil
}

// Decodificar transforma o JSON bruto de /Posicao em Posicoes.
func Decodificar(bruto []byte) (*Posicoes, error) {
	var p Posicoes
	if err := json.Unmarshal(bruto, &p); err != nil {
		return nil, fmt.Errorf("decodificando /Posicao: %w", err)
	}
	return &p, nil
}

// TotalVeiculos soma os veículos de todas as linhas.
func (p *Posicoes) TotalVeiculos() int {
	total := 0
	for _, l := range p.Linhas {
		total += len(l.Veiculos)
	}
	return total
}

// Parada é um ponto de ônibus, como /Parada/BuscarParadasPorLinha devolve.
type Parada struct {
	Codigo   int     `json:"cp"`
	Nome     string  `json:"np"`
	Endereco string  `json:"ed"`
	Lat      float64 `json:"py"`
	Lon      float64 `json:"px"`
}

// Previsao é a resposta de /Previsao/Parada: os próximos ônibus de cada linha
// que passa na parada, com o horário de chegada que a SPTrans prevê.
type Previsao struct {
	Hora   string          `json:"hr"` // hora da previsão, "HH:MM" (horário de SP)
	Parada *ParadaPrevista `json:"p"`  // nulo quando a parada não tem previsão
}

// ParadaPrevista é a parada dentro de Previsao.
type ParadaPrevista struct {
	Codigo int             `json:"cp"`
	Nome   string          `json:"np"`
	Lat    float64         `json:"py"`
	Lon    float64         `json:"px"`
	Linhas []LinhaPrevista `json:"l"`
}

// LinhaPrevista é uma linha que vai passar na parada.
type LinhaPrevista struct {
	Letreiro           string            `json:"c"`
	Codigo             int               `json:"cl"`
	Sentido            int               `json:"sl"`
	TerminalPrincipal  string            `json:"lt0"`
	TerminalSecundario string            `json:"lt1"`
	Veiculos           []VeiculoPrevisto `json:"vs"`
}

// Destino devolve para onde os ônibus desta linha estão indo.
func (l LinhaPrevista) Destino() string {
	return destino(l.Sentido, l.TerminalPrincipal, l.TerminalSecundario)
}

// VeiculoPrevisto é um ônibus a caminho da parada.
type VeiculoPrevisto struct {
	Prefixo   Prefixo   `json:"p"`
	Chegada   string    `json:"t"` // horário previsto de chegada, "HH:MM"
	Acessivel bool      `json:"a"`
	Horario   time.Time `json:"ta"` // horário da última posição
	Lat       float64   `json:"py"`
	Lon       float64   `json:"px"`
}
