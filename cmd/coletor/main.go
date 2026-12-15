// Comando coletor busca a posição de toda a frota de ônibus de São Paulo na
// API Olho Vivo em intervalos fixos e guarda cada resposta bruta em disco.
//
// Configuração por variáveis de ambiente:
//
//	SPTRANS_TOKEN      obrigatório: chave do aplicativo no portal da SPTrans
//	COLETOR_INTERVALO  intervalo entre coletas (padrão 30s)
//	COLETOR_DIR        pasta dos snapshots (padrão: %LOCALAPPDATA%\atrasabus no
//	                   Windows; fora do projeto, que costuma estar no OneDrive)
//	COLETOR_DIAS       quantos dias de snapshots guardar (padrão 30; 0 = nunca apagar)
//	OLHOVIVO_URL       endereço da API (padrão v2.1 oficial)
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/oguguca/atrasabus/internal/armazenamento"
	"github.com/oguguca/atrasabus/internal/coleta"
	"github.com/oguguca/atrasabus/internal/config"
	"github.com/oguguca/atrasabus/internal/olhovivo"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("coletor encerrado com erro", "erro", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Carregar()
	if err != nil {
		return err
	}

	// Ctrl+C (ou SIGTERM do Docker) cancela o contexto: o loop termina a
	// coleta em andamento e sai limpo.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cliente, err := olhovivo.NovoCliente(cfg.BaseURL, cfg.Token, 20*time.Second)
	if err != nil {
		return err
	}

	arquivo := armazenamento.NovoArquivo(cfg.Dir)
	log.Info("snapshots em disco", "pasta", cfg.Dir, "guardando_dias", cfg.Dias)
	go coleta.Faxina(ctx, arquivo, cfg.Dias, log)
	return coleta.Rodar(ctx, coleta.Config{
		Intervalo:     cfg.Intervalo,
		Cliente:       cliente,
		Armazenamento: arquivo,
		Log:           log,
	})
}
