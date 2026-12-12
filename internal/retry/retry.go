// Package retry repete operações que falham por motivo passageiro.
package retry

import (
	"context"
	"errors"
	"time"
)

// Fazer chama f até ela dar certo, até acabarem as tentativas, ou até
// deveTentar dizer que o erro não é passageiro. Entre tentativas espera
// "espera", dobrando a cada vez (backoff exponencial), e desiste na hora se o
// contexto for cancelado.
func Fazer[T any](
	ctx context.Context,
	tentativas int,
	espera time.Duration,
	deveTentar func(error) bool,
	f func(context.Context) (T, error),
) (T, error) {
	var zero T
	var err error

	for i := 0; i < tentativas; i++ {
		var v T
		v, err = f(ctx)
		if err == nil {
			return v, nil
		}
		if i == tentativas-1 || !deveTentar(err) {
			break
		}

		timer := time.NewTimer(espera)
		select {
		case <-ctx.Done():
			timer.Stop()
			return zero, errors.Join(err, ctx.Err())
		case <-timer.C:
		}
		espera *= 2
	}
	return zero, err
}
