// Comando coletor busca a posição de toda a frota de ônibus de São Paulo na
// API Olho Vivo em intervalos fixos e guarda cada resposta bruta em disco.
//
// Configuração por variáveis de ambiente:
//
//	SPTRANS_TOKEN      obrigatório: chave do aplicativo no portal da SPTrans
//	COLETOR_INTERVALO  intervalo entre coletas (padrão 30s)
//	COLETOR_DIR        pasta dos snapshots (padrão "dados")
//	OLHOVIVO_URL       endereço da API (padrão v2.1 oficial)
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/oguguca/atrasabus/internal/armazenamento"
	"github.com/oguguca/atrasabus/internal/olhovivo"
	"github.com/oguguca/atrasabus/internal/retry"
)

type config struct {
	token     string
	intervalo time.Duration
	dir       string
	baseURL   string
}

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("coletor encerrado com erro", "erro", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := carregarConfig()
	if err != nil {
		return err
	}

	// Ctrl+C (ou SIGTERM do Docker) cancela o contexto: o loop termina a
	// coleta em andamento e sai limpo.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cliente, err := olhovivo.NovoCliente(cfg.baseURL, cfg.token, 20*time.Second)
	if err != nil {
		return err
	}
	armaz := armazenamento.NovoArquivo(cfg.dir)

	// Token recusado na partida é erro de configuração: não adianta insistir.
	// Qualquer outra falha (rede, API fora do ar) é passageira: o loop segue e
	// o login é refeito sozinho na primeira coleta que receber 401.
	if err := cliente.Autenticar(ctx); err != nil {
		if errors.Is(err, olhovivo.ErrTokenRecusado) {
			return err
		}
		log.Warn("login inicial falhou; seguindo e tentando de novo", "erro", err)
	}

	log.Info("coletor iniciado", "intervalo", cfg.intervalo, "dir", cfg.dir)

	ticker := time.NewTicker(cfg.intervalo)
	defer ticker.Stop()

	for {
		coletar(ctx, log, cliente, armaz, cfg.intervalo)

		select {
		case <-ctx.Done():
			log.Info("coletor encerrado")
			return nil
		case <-ticker.C:
		}
	}
}

// coletar faz uma rodada: busca, salva o bruto e registra um resumo. Nunca
// derruba o processo: falha numa rodada só vira log, e a próxima tenta de novo.
func coletar(ctx context.Context, log *slog.Logger, cliente *olhovivo.Cliente, armaz *armazenamento.Arquivo, intervalo time.Duration) {
	inicio := time.Now()

	// A rodada inteira, com retentativas, precisa caber no intervalo, senão as
	// coletas se acumulam.
	ctxRodada, cancel := context.WithTimeout(ctx, intervalo)
	defer cancel()

	bruto, err := retry.Fazer(ctxRodada, 3, 2*time.Second, passageiro, cliente.Posicoes)
	if err != nil {
		if ctx.Err() == nil {
			log.Error("coleta falhou", "erro", err, "duracao", desde(inicio))
		}
		return
	}

	caminho, err := armaz.Salvar(inicio, bruto)
	if err != nil {
		log.Error("falha ao salvar snapshot", "erro", err)
		return
	}

	pos, err := olhovivo.Decodificar(bruto)
	if err != nil {
		log.Warn("snapshot salvo, mas o JSON não decodificou", "arquivo", caminho, "erro", err)
		return
	}

	log.Info("snapshot coletado",
		"hora_api", pos.Hora,
		"linhas", len(pos.Linhas),
		"veiculos", pos.TotalVeiculos(),
		"bytes", len(bruto),
		"arquivo", caminho,
		"duracao", desde(inicio),
	)
}

// passageiro diz se vale tentar de novo. Token recusado e cancelamento não
// melhoram com o tempo; erros de rede e 5xx costumam melhorar.
func passageiro(err error) bool {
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

func carregarConfig() (config, error) {
	cfg := config{
		token:     os.Getenv("SPTRANS_TOKEN"),
		intervalo: 30 * time.Second,
		dir:       valorOuPadrao("COLETOR_DIR", "dados"),
		baseURL:   valorOuPadrao("OLHOVIVO_URL", olhovivo.BaseURLPadrao),
	}
	if cfg.token == "" {
		return cfg, errors.New("variável de ambiente SPTRANS_TOKEN não definida")
	}
	if v := os.Getenv("COLETOR_INTERVALO"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < 5*time.Second {
			return cfg, fmt.Errorf("COLETOR_INTERVALO inválido %q: use algo como 30s (mínimo 5s)", v)
		}
		cfg.intervalo = d
	}
	return cfg, nil
}

func valorOuPadrao(chave, padrao string) string {
	if v := os.Getenv(chave); v != "" {
		return v
	}
	return padrao
}
