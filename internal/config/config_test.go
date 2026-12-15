package config

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestDiasGuardados(t *testing.T) {
	t.Setenv("SPTRANS_TOKEN", "x")
	for valor, quer := range map[string]int{"": 30, "7": 7, "0": 0} {
		t.Setenv("COLETOR_DIAS", valor)
		cfg, err := Carregar()
		if err != nil || cfg.Dias != quer {
			t.Errorf("COLETOR_DIAS=%q: %d, %v; queria %d", valor, cfg.Dias, err, quer)
		}
	}
	for _, ruim := range []string{"-1", "trinta", "2.5"} {
		t.Setenv("COLETOR_DIAS", ruim)
		if _, err := Carregar(); err == nil {
			t.Errorf("COLETOR_DIAS=%q deveria dar erro", ruim)
		}
	}
}

func TestPastaDeDadosForaDoProjeto(t *testing.T) {
	t.Setenv("SPTRANS_TOKEN", "x")
	t.Setenv("COLETOR_DIR", "")
	cfg, err := Carregar()
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(cfg.Dir) || !strings.HasSuffix(cfg.Dir, "atrasabus") {
		t.Errorf("pasta padrão %q: queria uma pasta absoluta do usuário terminando em atrasabus", cfg.Dir)
	}
	t.Setenv("COLETOR_DIR", "outra")
	if cfg, _ := Carregar(); cfg.Dir != "outra" {
		t.Errorf("COLETOR_DIR ignorada: %q", cfg.Dir)
	}
}
