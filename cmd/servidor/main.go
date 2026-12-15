// Comando servidor roda a coleta e, no mesmo processo, serve o site e a API
// com a posição mais recente da frota.
//
// Por enquanto coleta e API dividem o processo porque a posição atual vive em
// memória. Quando entrar um banco (ou Redis), dá para separar os dois.
//
// Configuração por variáveis de ambiente (além das do coletor):
//
//	SERVIDOR_ENDERECO  onde escutar (padrão 127.0.0.1:8080, só esta máquina)
//	SITE_DIR           pasta do site estático (padrão "web")
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/oguguca/atrasabus/internal/api"
	"github.com/oguguca/atrasabus/internal/armazenamento"
	"github.com/oguguca/atrasabus/internal/coleta"
	"github.com/oguguca/atrasabus/internal/config"
	"github.com/oguguca/atrasabus/internal/olhovivo"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("servidor encerrado com erro", "erro", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Carregar()
	if err != nil {
		return err
	}
	endereco := config.ValorOuPadrao("SERVIDOR_ENDERECO", "127.0.0.1:8080")
	siteDir := config.ValorOuPadrao("SITE_DIR", "web")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cliente, err := olhovivo.NovoCliente(cfg.BaseURL, cfg.Token, 20*time.Second)
	if err != nil {
		return err
	}

	servidorAPI := api.Novo(3*cfg.Intervalo, cliente, log)

	mux := http.NewServeMux()
	mux.Handle("/api/", servidorAPI.Rotas())
	mux.Handle("/", http.FileServer(http.Dir(siteDir)))

	srv := &http.Server{
		Addr:              endereco,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	erros := make(chan error, 2)

	go func() {
		log.Info("servidor HTTP no ar", "endereco", "http://"+endereco)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			erros <- err
		}
	}()

	go func() {
		erros <- coleta.Rodar(ctx, coleta.Config{
			Intervalo:     cfg.Intervalo,
			Cliente:       cliente,
			Armazenamento: armazenamento.NovoArquivo(cfg.Dir),
			Log:           log,
			AoColetar: func(s coleta.Snapshot) {
				servidorAPI.Atualizar(s.Posicoes, s.Instante)
			},
		})
	}()

	// Espera Ctrl+C ou uma falha; depois desliga o HTTP com calma.
	var falha error
	select {
	case <-ctx.Done():
	case falha = <-erros:
		stop()
	}

	desligar, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(desligar); err != nil {
		log.Warn("desligamento do HTTP não terminou limpo", "erro", err)
	}
	log.Info("servidor encerrado")
	return falha
}
