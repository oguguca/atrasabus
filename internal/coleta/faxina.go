package coleta

import (
	"context"
	"log/slog"
	"time"

	"github.com/oguguca/atrasabus/internal/armazenamento"
)

// cadaFaxina: de quanto em quanto tempo procurar dias velhos para apagar.
const cadaFaxina = 6 * time.Hour

// Faxina apaga os snapshots com mais de dias dias: agora e depois a cada
// cadaFaxina, até ctx acabar. dias <= 0 não apaga nada.
func Faxina(ctx context.Context, a *armazenamento.Arquivo, dias int, log *slog.Logger) {
	if dias <= 0 {
		return
	}
	limpar := func() {
		apagados, err := a.ApagarAntesDe(time.Now().UTC().AddDate(0, 0, -dias))
		if err != nil {
			log.Error("faxina dos snapshots antigos", "erro", err)
		}
		if len(apagados) > 0 {
			log.Info("snapshots antigos apagados", "dias_apagados", apagados, "guardando_dias", dias)
		}
	}
	limpar()
	t := time.NewTicker(cadaFaxina)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			limpar()
		}
	}
}
