// Comando servidor roda a coleta e, no mesmo processo, serve o site e a API
// com a posição mais recente da frota.
//
// Por enquanto coleta e API dividem o processo porque a posição atual vive em
// memória. Quando entrar um banco (ou Redis), dá para separar os dois.
//
// Configuração por variáveis de ambiente (além das do coletor):
//
//	AO_VIVO_INTERVALO  de quanto em quanto tempo buscar a frota para o mapa (padrão 10s);
//	                   em disco continua indo uma coleta a cada COLETOR_INTERVALO
//	SERVIDOR_ENDERECO  onde escutar (padrão 127.0.0.1:8080, só esta máquina)
//	SITE_DIR           pasta do site estático (padrão "web")
//	GTFS_ARQUIVO       GTFS da SPTrans para calcular rotas (padrão dados/gtfs/gtfs.zip)
//	GEMINI_API_KEY     chave do Gemini; sem ela, as rotas saem sem explicação da IA
//	GEMINI_MODELO      modelo do Gemini (padrão: o Flash mais novo da chave)
//	LUGARES_USER_AGENT identificação do programa para o Nominatim
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/oguguca/atrasabus/internal/api"
	"github.com/oguguca/atrasabus/internal/armazenamento"
	"github.com/oguguca/atrasabus/internal/coleta"
	"github.com/oguguca/atrasabus/internal/config"
	"github.com/oguguca/atrasabus/internal/gtfs"
	"github.com/oguguca/atrasabus/internal/ia"
	"github.com/oguguca/atrasabus/internal/lugares"
	"github.com/oguguca/atrasabus/internal/olhovivo"
	"github.com/oguguca/atrasabus/internal/rota"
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
	ligarViagem(servidorAPI, log)

	mux := http.NewServeMux()
	mux.Handle("/api/", servidorAPI.Rotas())
	mux.Handle("/", semCacheVelho(http.FileServer(http.Dir(siteDir))))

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

	arquivo := armazenamento.NovoArquivo(cfg.Dir)
	log.Info("snapshots em disco", "pasta", cfg.Dir, "guardando_dias", cfg.Dias)
	go coleta.Faxina(ctx, arquivo, cfg.Dias, log)
	go func() {
		aquecer(servidorAPI, arquivo, log)
		erros <- coleta.Rodar(ctx, coleta.Config{
			Intervalo:     min(cfg.AoVivo, cfg.Intervalo),
			GuardarACada:  cfg.Intervalo,
			Cliente:       cliente,
			Armazenamento: arquivo,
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

// aquecer relê as coletas dos últimos 15 min do disco, para o servidor
// reiniciado já saber quem está parado (precisa de 10 min) e quem anda
// grudado (5 min). Elas não vão para o mapa: só alimentam o histórico.
func aquecer(s *api.Servidor, a *armazenamento.Arquivo, log *slog.Logger) {
	inicio := time.Now()
	snaps, err := coleta.Recentes(a, inicio, 15*time.Minute, 2*time.Minute)
	if err != nil {
		log.Warn("não deu para ler o histórico do disco; começando do zero", "erro", err)
		return
	}
	for _, sn := range snaps {
		s.Aquecer(sn.Posicoes, sn.Instante)
	}
	if len(snaps) > 0 {
		log.Info("histórico recuperado do disco", "coletas", len(snaps),
			"desde", snaps[0].Instante.Local().Format("15:04:05"), "duracao", time.Since(inicio).Round(time.Millisecond))
	}
}

// semCacheVelho manda o navegador conferir o site a cada visita. Sem isso ele
// guarda app.js por conta própria e, depois de uma mudança, roda a versão
// velha. Arquivo igual volta como 304 (sem corpo), então custa pouco.
func semCacheVelho(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		h.ServeHTTP(w, r)
	})
}

// ligarViagem liga a aba "Para onde vamos": busca de endereços, rotas pelo
// GTFS (carregado em segundo plano, leva alguns segundos) e IA, se houver chave.
func ligarViagem(s *api.Servidor, log *slog.Logger) {
	s.DefinirLugares(lugares.Novo(
		config.ValorOuPadrao("NOMINATIM_URL", lugares.URLPadrao),
		config.ValorOuPadrao("LUGARES_USER_AGENT", "transit-route-planner/0.1"),
	))

	if chave := os.Getenv("GEMINI_API_KEY"); chave != "" {
		c := ia.Novo(config.ValorOuPadrao("GEMINI_URL", ia.URLPadrao), chave, os.Getenv("GEMINI_MODELO"))
		s.DefinirIA(c, c.Modelo)
		log.Info("explicação por IA ligada (Gemini)")
	} else {
		log.Info("sem GEMINI_API_KEY: rotas sem explicação da IA")
	}

	arquivo := config.ValorOuPadrao("GTFS_ARQUIVO", filepath.Join("dados", "gtfs", "gtfs.zip"))
	go func() {
		if _, err := os.Stat(arquivo); errors.Is(err, os.ErrNotExist) {
			s.DefinirSituacaoRotas(api.RotasSemGTFS)
			log.Warn("sem GTFS: a aba Para onde vamos fica sem rotas", "arquivo", arquivo)
			return
		}
		inicio := time.Now()
		feed, err := gtfs.Carregar(arquivo)
		if err != nil {
			s.DefinirSituacaoRotas(api.RotasErro)
			log.Error("lendo GTFS", "arquivo", arquivo, "erro", err)
			return
		}
		s.DefinirMalha(feed)
		s.DefinirPlanejador(rota.Novo(feed))
		s.DefinirCorretor(lugares.NovoCorretor(feed.Nomes()))
		log.Info("GTFS carregado", "paradas", len(feed.Paradas), "linhas", len(feed.Linhas),
			"padroes", len(feed.Padroes), "duracao", time.Since(inicio).Round(time.Millisecond))
	}()
}
