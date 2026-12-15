package coleta

import (
	"time"

	"github.com/oguguca/atrasabus/internal/armazenamento"
	"github.com/oguguca/atrasabus/internal/olhovivo"
)

// Recentes lê do disco as coletas da última janela antes de agora, para o
// servidor reiniciado não começar sem histórico (sem saber quem está parado
// há 1 hora ou quem anda grudado). Só vale o trecho contínuo que chega até
// agora: se houve um buraco maior que folga (servidor desligado), o que veio
// antes dele não serve, porque um ônibus pode ter saído e voltado no meio.
func Recentes(a *armazenamento.Arquivo, agora time.Time, janela, folga time.Duration) ([]Snapshot, error) {
	lidos, err := a.LerEntre(agora.Add(-janela), agora)
	if err != nil {
		return nil, err
	}
	inicio := len(lidos)
	seguinte := agora
	for i := len(lidos) - 1; i >= 0; i-- {
		if seguinte.Sub(lidos[i].Instante) > folga {
			break
		}
		inicio = i
		seguinte = lidos[i].Instante
	}
	snaps := make([]Snapshot, 0, len(lidos)-inicio)
	for _, l := range lidos[inicio:] {
		pos, err := olhovivo.Decodificar(l.Dados)
		if err != nil {
			continue // arquivo estranho: pula, os outros ainda servem
		}
		snaps = append(snaps, Snapshot{Instante: l.Instante, Posicoes: pos})
	}
	return snaps, nil
}
