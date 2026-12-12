package retry

import (
	"context"
	"errors"
	"testing"
	"time"
)

var errPassageiro = errors.New("passageiro")
var errFatal = errors.New("fatal")

func sempre(error) bool { return true }

func TestSucessoDepoisDeFalhas(t *testing.T) {
	chamadas := 0
	v, err := Fazer(context.Background(), 3, time.Millisecond, sempre, func(context.Context) (int, error) {
		chamadas++
		if chamadas < 3 {
			return 0, errPassageiro
		}
		return 42, nil
	})
	if err != nil || v != 42 {
		t.Fatalf("v=%d err=%v", v, err)
	}
	if chamadas != 3 {
		t.Errorf("chamadas = %d, esperava 3", chamadas)
	}
}

func TestDesisteAposTodasAsTentativas(t *testing.T) {
	chamadas := 0
	_, err := Fazer(context.Background(), 3, time.Millisecond, sempre, func(context.Context) (int, error) {
		chamadas++
		return 0, errPassageiro
	})
	if !errors.Is(err, errPassageiro) || chamadas != 3 {
		t.Fatalf("chamadas=%d err=%v", chamadas, err)
	}
}

func TestNaoRepeteErroFatal(t *testing.T) {
	chamadas := 0
	deveTentar := func(err error) bool { return !errors.Is(err, errFatal) }
	_, err := Fazer(context.Background(), 5, time.Millisecond, deveTentar, func(context.Context) (int, error) {
		chamadas++
		return 0, errFatal
	})
	if !errors.Is(err, errFatal) || chamadas != 1 {
		t.Fatalf("chamadas=%d err=%v", chamadas, err)
	}
}

func TestParaQuandoContextoCancela(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	chamadas := 0
	_, err := Fazer(ctx, 5, time.Hour, sempre, func(context.Context) (int, error) {
		chamadas++
		cancel()
		return 0, errPassageiro
	})
	if !errors.Is(err, context.Canceled) || chamadas != 1 {
		t.Fatalf("chamadas=%d err=%v", chamadas, err)
	}
}
