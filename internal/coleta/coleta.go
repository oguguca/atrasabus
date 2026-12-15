// Package coleta roda o loop que busca as posições da frota em intervalos
// fixos, guarda cada resposta bruta e avisa quem estiver interessado.
//
// Fica separado do main para ser usado tanto pelo coletor sozinho quanto pelo
// servidor que também atende a API.
package coleta

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/oguguca/atrasabus/internal/armazenamento"
	"github.com/oguguca/atrasabus/internal/olhovivo"
	"github.com/oguguca/atrasabus/internal/retry"
)

// Snapshot é o resultado de uma rodada de coleta.
type Snapshot struct {
	Instante time.Time
	Posicoes *olhovivo.Posicoes
}

// Config reúne o que o loop precisa.
type Config struct {
	Intervalo     time.Duration
	Cliente       *olhovivo.Cliente
	Armazenamento *armazenamento.Arquivo
	Log           *slog.Logger

	// GuardarACada separa o mapa ao vivo do arquivo: dá para buscar a cada
	// 10 s e guardar em disco só a cada 30 s. Zero guarda toda coleta.
	GuardarACada time.Duration

	// AoColetar, se não for nil, é chamada a cada snapshot decodificado.
	// Roda na goroutine do loop: deve ser rápida e não bloquear.
	AoColetar func(Snapshot)
}

// Rodar faz login e coleta até o contexto ser cancelado. Só devolve erro se o
// token for recusado na partida (erro de configuração); falhas de rede ou da
// API viram log e a próxima rodada tenta de novo.
func Rodar(ctx context.Context, cfg Config) error {
	if err := cfg.Cliente.Autenticar(ctx); err != nil {
		if errors.Is(err, olhovivo.ErrTokenRecusado) {
			return err
		}
		cfg.Log.Warn("login inicial falhou; seguindo e tentando de novo", "erro", err)
	}

	cfg.Log.Info("coleta iniciada", "intervalo", cfg.Intervalo, "guardar_a_cada", cfg.GuardarACada)

	ticker := time.NewTicker(cfg.Intervalo)
	defer ticker.Stop()

	var guardada time.Time
	for {
		rodada(ctx, cfg, &guardada)

		select {
		case <-ctx.Done():
			cfg.Log.Info("coleta encerrada")
			return nil
		case <-ticker.C:
		}
	}
}

// horaDeGuardar diz se a coleta de agora vai para o disco. A folga de meio
// intervalo evita pular uma vez quando o relógio atrasa uns milissegundos.
func horaDeGuardar(ultima, agora time.Time, cada, intervalo time.Duration) bool {
	return cada <= 0 || ultima.IsZero() || agora.Sub(ultima) >= cada-intervalo/2
}

// rodada faz uma coleta: busca, salva o bruto (quando é hora), decodifica e
// avisa. guardada é o horário da última coleta salva em disco.
func rodada(ctx context.Context, cfg Config, guardada *time.Time) {
	inicio := time.Now()

	// A rodada inteira, com retentativas, precisa caber no intervalo, senão as
	// coletas se acumulam.
	ctxRodada, cancel := context.WithTimeout(ctx, cfg.Intervalo)
	defer cancel()

	bruto, err := retry.Fazer(ctxRodada, 3, 2*time.Second, Passageiro, cfg.Cliente.Posicoes)
	if err != nil {
		if ctx.Err() == nil {
			cfg.Log.Error("coleta falhou", "erro", err, "duracao", desde(inicio))
		}
		return
	}

	caminho := "(não guardado)"
	if horaDeGuardar(*guardada, inicio, cfg.GuardarACada, cfg.Intervalo) {
		if caminho, err = cfg.Armazenamento.Salvar(inicio, bruto); err != nil {
			cfg.Log.Error("falha ao salvar snapshot", "erro", err)
			// Segue: a API ainda pode servir a posição mais recente.
		} else {
			*guardada = inicio
		}
	}

	pos, err := olhovivo.Decodificar(bruto)
	if err != nil {
		cfg.Log.Warn("o JSON da coleta não decodificou", "arquivo", caminho, "erro", err)
		return
	}

	cfg.Log.Info("snapshot coletado",
		"hora_api", pos.Hora,
		"linhas", len(pos.Linhas),
		"veiculos", pos.TotalVeiculos(),
		"bytes", len(bruto),
		"arquivo", caminho,
		"duracao", desde(inicio),
	)

	if cfg.AoColetar != nil {
		cfg.AoColetar(Snapshot{Instante: inicio, Posicoes: pos})
	}
}

// Passageiro diz se vale tentar de novo. Token recusado e cancelamento não
// melhoram com o tempo; erros de rede, 429 e 5xx costumam melhorar.
func Passageiro(err error) bool {
	if errors.Is(err, olhovivo.ErrTokenRecusado) || errors.Is(err, context.Canceled) {
		return false
	}
	var es *olhovivo.ErroStatus
	if errors.As(err, &es) {
		return es.Status >= 500 || es.Status == 429
	}
	return true
}

func desde(t time.Time) time.Duration {
	return time.Since(t).Round(time.Millisecond)
}
