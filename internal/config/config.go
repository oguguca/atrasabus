// Package config lê a configuração comum aos comandos a partir de variáveis
// de ambiente.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/oguguca/atrasabus/internal/olhovivo"
)

// Config é a configuração da coleta.
type Config struct {
	Token     string
	Intervalo time.Duration // de quanto em quanto tempo guardar a frota em disco
	AoVivo    time.Duration // de quanto em quanto tempo o servidor atualiza o mapa
	Dir       string
	Dias      int // dias de snapshots guardados; 0 = nunca apagar
	BaseURL   string
}

// diasPadrao: ~490 MB por dia, então um mês ocupa ~15 GB.
const diasPadrao = 30

// Carregar lê SPTRANS_TOKEN (obrigatória), COLETOR_INTERVALO,
// AO_VIVO_INTERVALO, COLETOR_DIR, COLETOR_DIAS e OLHOVIVO_URL.
func Carregar() (Config, error) {
	cfg := Config{
		Token:   os.Getenv("SPTRANS_TOKEN"),
		Dir:     ValorOuPadrao("COLETOR_DIR", PastaPadrao()),
		BaseURL: ValorOuPadrao("OLHOVIVO_URL", olhovivo.BaseURLPadrao),
	}
	if cfg.Token == "" {
		return cfg, errors.New("variável de ambiente SPTRANS_TOKEN não definida")
	}
	var err error
	if cfg.Intervalo, err = duracao("COLETOR_INTERVALO", 30*time.Second); err != nil {
		return cfg, err
	}
	// Cada ônibus manda posição a cada ~45 s, em horários espalhados: a cada
	// 10 s chega posição nova de uns 20% da frota.
	if cfg.AoVivo, err = duracao("AO_VIVO_INTERVALO", 10*time.Second); err != nil {
		return cfg, err
	}
	cfg.Dias = diasPadrao
	if v := os.Getenv("COLETOR_DIAS"); v != "" {
		if cfg.Dias, err = strconv.Atoi(v); err != nil || cfg.Dias < 0 {
			return cfg, fmt.Errorf("COLETOR_DIAS inválido %q: use um número de dias (0 = nunca apagar)", v)
		}
	}
	return cfg, nil
}

// PastaPadrao é onde os snapshots ficam se COLETOR_DIR não for dada: a pasta
// de dados locais do usuário (no Windows, %LOCALAPPDATA%\atrasabus). Fora da
// pasta do projeto, porque o projeto costuma ficar em pasta sincronizada
// (OneDrive, Dropbox), e ~490 MB por dia lotariam a nuvem.
func PastaPadrao() string {
	base, err := os.UserCacheDir()
	if err != nil {
		return "dados"
	}
	return filepath.Join(base, "atrasabus")
}

func duracao(chave string, padrao time.Duration) (time.Duration, error) {
	v := os.Getenv(chave)
	if v == "" {
		return padrao, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d < 5*time.Second {
		return 0, fmt.Errorf("%s inválido %q: use algo como %v (mínimo 5s)", chave, v, padrao)
	}
	return d, nil
}

// ValorOuPadrao devolve a variável de ambiente chave, ou padrao se vazia.
func ValorOuPadrao(chave, padrao string) string {
	if v := os.Getenv(chave); v != "" {
		return v
	}
	return padrao
}
