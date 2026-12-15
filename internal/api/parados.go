package api

import "time"

// Um ônibus que não sai de um raio de raioParado metros há tempoParado ou
// mais está parado: no ponto final esperando a hora de sair, recolhido,
// quebrado. O GPS dele continua mandando posição, então ele aparece no mapa
// (está mesmo ali), mas não está rodando. Medido em 15/12/2026, 16h: 14% da
// frota estava assim, 4,5% havia mais de 1 hora.
const (
	raioParado  = 100.0 // metros
	tempoParado = 10 * 60
	// Ônibus que some da resposta e volta no mesmo lugar continua parado
	// desde antes; depois desse tempo sumido, o histórico dele é esquecido.
	esquecerSumido = 30 * time.Minute
)

// ancora é onde o ônibus parou e desde quando (horário do GPS).
type ancora struct {
	lat, lon float64
	desde    int64
	visto    time.Time // última coleta em que o ônibus apareceu
}

type ancoras map[string]ancora

// acompanharParados atualiza a âncora de cada ônibus: fica a mesma enquanto
// ele não se afasta mais que raioParado dela, e muda para a posição nova
// quando ele se afasta. Comparar com a âncora (e não com a posição anterior)
// impede que um ônibus andando devagar pareça parado.
func acompanharParados(anterior ancoras, vs []veiculo, agora time.Time) ancoras {
	novo := make(ancoras, len(vs))
	for p, a := range anterior {
		if agora.Sub(a.visto) <= esquecerSumido {
			novo[p] = a
		}
	}
	for _, v := range vs {
		a, ok := novo[v.prefixo]
		if !ok || metros(a.lat, a.lon, v.lat, v.lon) > raioParado {
			a = ancora{lat: v.lat, lon: v.lon, desde: v.horario}
		}
		a.visto = agora
		novo[v.prefixo] = a
	}
	return novo
}

// marcarParados preenche paradoDesde de quem está parado há tempoParado ou
// mais, e devolve quantos são.
func marcarParados(vs []veiculo, a ancoras) int {
	n := 0
	for i := range vs {
		an := a[vs[i].prefixo]
		if vs[i].horario-an.desde >= tempoParado {
			vs[i].paradoDesde = an.desde
			n++
		}
	}
	return n
}
