package api

import (
	"errors"
	"strings"
)

// trechoRota é uma condução de ônibus da rota escolhida no site: a linha
// (letreiro) e para onde ela vai, como no GTFS ("1701-21|Metrô Tucuruvi").
type trechoRota struct {
	letreiro, destino string
}

// maxTrechos: uma rota tem até 4 conduções; folga para não recusar à toa.
const maxTrechos = 8

func lerTrechos(valores []string) ([]trechoRota, error) {
	var ts []trechoRota
	for _, v := range valores {
		if v == "" {
			continue
		}
		letreiro, destino, ok := strings.Cut(v, "|")
		if !ok || letreiro == "" || destino == "" {
			return nil, errors.New("trecho deve ser letreiro|destino, ex.: 1701-21|Metrô Tucuruvi")
		}
		ts = append(ts, trechoRota{letreiro, destino})
	}
	if len(ts) > maxTrechos {
		return nil, errors.New("trechos demais")
	}
	return ts, nil
}

// daRota devolve só os ônibus que servem à rota: das linhas dela e indo
// para o mesmo lado. Se o destino do GTFS é um dos dois terminais que a
// SPTrans informa para a linha, fica só quem vai para ele; se não é (linha
// circular, nome escrito diferente), fica a linha toda, porque não dá para
// saber o sentido sem chutar.
func (e *estado) daRota(ts []trechoRota) []veiculo {
	type regra struct {
		destino          string
		sentidoConhecido bool
	}
	regras := make(map[string][]regra, len(ts))
	for _, t := range ts {
		destino := nomeComparavel(t.destino)
		conhecido := false
		for _, l := range e.linhas {
			if l.letreiro == t.letreiro &&
				(nomeComparavel(l.terminais[0]) == destino || nomeComparavel(l.terminais[1]) == destino) {
				conhecido = true
				break
			}
		}
		regras[t.letreiro] = append(regras[t.letreiro], regra{destino, conhecido})
	}
	vs := make([]veiculo, 0, 64)
	for _, v := range e.veiculos {
		for _, r := range regras[v.linha] {
			if !r.sentidoConhecido || nomeComparavel(v.destino) == r.destino {
				vs = append(vs, v)
				break
			}
		}
	}
	return vs
}

var tirarAcento = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ã", "a",
	"é", "e", "ê", "e", "í", "i",
	"ó", "o", "ô", "o", "õ", "o", "ú", "u", "ü", "u", "ç", "c",
)

// nomeComparavel deixa "METRÔ TUCURUVI" e "Metrô Tucuruvi" iguais.
func nomeComparavel(s string) string {
	return tirarAcento.Replace(strings.Join(strings.Fields(strings.ToLower(s)), " "))
}
