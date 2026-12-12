package main

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const baseURL = "http://api.olhovivo.sptrans.com.br/v2.1"

func main() {
	fmt.Println("Observatório do Ônibus SP: coletor iniciando")

	token := os.Getenv("SPTRANS_TOKEN")
	if token == "" {
		fmt.Println("erro: variável de ambiente SPTRANS_TOKEN não definida")
		os.Exit(1)
	}

	cliente := &http.Client{Timeout: 10 * time.Second}

	autenticado, err := autenticar(cliente, token)
	if err != nil {
		fmt.Println("erro ao autenticar:", err)
		os.Exit(1)
	}
	if !autenticado {
		fmt.Println("a SPTrans recusou o token (resposta false)")
		os.Exit(1)
	}

	fmt.Println("autenticado na SPTrans")
}

// autenticar faz login na API Olho Vivo e devolve true se o token foi aceito.
func autenticar(cliente *http.Client, token string) (bool, error) {
	endereco := baseURL + "/Login/Autenticar?token=" + url.QueryEscape(token)

	resp, err := cliente.Post(endereco, "application/json", nil)
	if err != nil {
		return false, fmt.Errorf("requisição falhou: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("status inesperado: %d", resp.StatusCode)
	}

	corpo, err := io.ReadAll(resp.Body)
	if err != nil {
		return false, fmt.Errorf("leitura da resposta falhou: %w", err)
	}

	return strings.TrimSpace(string(corpo)) == "true", nil
}
