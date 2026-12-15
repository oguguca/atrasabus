package api

import "slices"

// Ônibus cujo GPS está mais de gpsVelho segundos atrás do resto da frota não
// entra em nada: a SPTrans continua mandando a última posição de quem parou
// de transmitir (medido em 15/12/2026: 14 ônibus com mais de 5 min, o pior
// com 3 h), e ele pode não estar mais ali. O normal é uma posição a cada
// ~45 s; 180 s são três posições perdidas seguidas.
const gpsVelho = 180

// referenciaGPS é o "agora" da frota pelo relógio da própria SPTrans: o
// horário do GPS no percentil 90. Não usa o relógio deste servidor, que pode
// estar errado, nem o maior horário, que um único ônibus com relógio
// adiantado estragaria.
func referenciaGPS(vs []veiculo) int64 {
	if len(vs) == 0 {
		return 0
	}
	hs := make([]int64, len(vs))
	for i, v := range vs {
		hs[i] = v.horario
	}
	slices.Sort(hs)
	return hs[len(hs)*9/10]
}

// semGPSVelho devolve só os ônibus com GPS recente em relação a ref.
func semGPSVelho(vs []veiculo, ref int64) []veiculo {
	frescos := vs[:0:0]
	for _, v := range vs {
		if ref-v.horario <= gpsVelho {
			frescos = append(frescos, v)
		}
	}
	return frescos
}
