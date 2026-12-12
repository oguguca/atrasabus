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
type Linha struct {
	Letreiro    string    `json:"c"`   // letreiro completo, ex.: "8000-10"
	Codigo      int       `json:"cl"`  // código interno da linha
	Sentido     int       `json:"sl"`  // 1 = principal -> secundário, 2 = volta
	Destino     string    `json:"lt0"` // letreiro de destino
	Origem      string    `json:"lt1"` // letreiro de origem
	QtdVeiculos int       `json:"qv"`
	Veiculos    []Veiculo `json:"vs"`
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
