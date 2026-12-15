package lugares

import "testing"

func TestCorrigir(t *testing.T) {
	c := NovoCorretor([]string{
		"Parque Ibirapuera", "Av. Ibirapuera", "Term. Pq. Ibirapuera",
		"Av. Paulista", "Paulista", "Consolação", "Terminal Pinheiros",
		"Rua Augusta", "Estação da Luz", "Tatuapé",
	})
	casos := []struct{ digitado, quer string }{
		{"Parque Ibiapuera", "Parque Ibirapuera"}, // letra faltando
		{"av paulsita", "av paulista"},            // letras trocadas
		{"Estacao da Luz", "Estacao da Luz"},      // acento faltando não é erro
		{"Estação da Lux", "Estação da Lux"},      // palavra curta: arriscado demais
		{"Terminal Pinhieros", "Terminal Pinheiros"},
		{"tatuape", "tatuape"},                   // sem acento, já conhecida
		{"Rua Augusta 1500", "Rua Augusta 1500"}, // número fica
		{"Rua Xyzwk", "Rua Xyzwk"},               // nada parecido: não inventa
		{"Ibiraquera", "Ibirapuera"},
		{"PARQUE IBIAPUERA", "PARQUE IBIRAPUERA"},
		{"consolacão", "consolacão"}, // conhecida, só o acento diferente
	}
	for _, k := range casos {
		if got := c.Corrigir(k.digitado); got != k.quer {
			t.Errorf("Corrigir(%q) = %q, queria %q", k.digitado, got, k.quer)
		}
	}
}

func TestCorretorVazioNaoMexe(t *testing.T) {
	var c *Corretor
	if got := c.Corrigir("Parque Ibiapuera"); got != "Parque Ibiapuera" {
		t.Errorf("corretor nil mudou o texto: %q", got)
	}
}
