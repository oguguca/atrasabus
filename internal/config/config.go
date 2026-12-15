// Package config lê a configuração comum aos comandos a partir de variáveis
// de ambiente.
package config

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/oguguca/atrasabus/internal/olhovivo"
)

// Config é a configuração da coleta.
type Config struct {
	Token     string
	Intervalo time.Duration
	Dir       string
	BaseURL   string
}

// Carregar lê SPTRANS_TOKEN (obrigatória), COLETOR_INTERVALO, COLETOR_DIR e
// OLHOVIVO_URL.
func Carregar() (Config, error) {
	cfg := Config{
		Token:     os.Getenv("SPTRANS_TOKEN"),
		Intervalo: 30 * time.Second,
		Dir:       ValorOuPadrao("COLETOR_DIR", "dados"),
		BaseURL:   ValorOuPadrao("OLHOVIVO_URL", olhovivo.BaseURLPadrao),
	}
	if cfg.Token == "" {
		return cfg, errors.New("variável de ambiente SPTRANS_TOKEN não definida")
	}
	if v := os.Getenv("COLETOR_INTERVALO"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < 5*time.Second {
			return cfg, fmt.Errorf("COLETOR_INTERVALO inválido %q: use algo como 30s (mínimo 5s)", v)
		}
		cfg.Intervalo = d
	}
	return cfg, nil
}

// ValorOuPadrao devolve a variável de ambiente chave, ou padrao se vazia.
func ValorOuPadrao(chave, padrao string) string {
	if v := os.Getenv(chave); v != "" {
		return v
	}
	return padrao
}
