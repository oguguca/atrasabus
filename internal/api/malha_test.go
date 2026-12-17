package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/oguguca/atrasabus/internal/gtfs"
)

// feedMalha: a 8319-10 tem ida (com uma variação rara que pula a parada 20) e
// volta; a 1000-10 é circular; o metrô não pode aparecer.
func feedMalha(t *testing.T) *gtfs.Feed {
	t.Helper()
	f, err := gtfs.DeTextos(map[string]string{
		"stops.txt": "stop_id,stop_name,stop_desc,stop_lat,stop_lon\n" +
			"10,Lapa,R. Guaicurus,-23.5490,-46.7410\n20,Meio,,-23.5500,-46.7400\n30,Pompeia,,-23.5510,-46.7390\n" +
			"40,Estação,,-23.5500,-46.7405\n",
		"routes.txt": "route_id,route_short_name,route_long_name,route_type\n" +
			"a,8319-10,X,3\nb,1000-10,Circular,3\nc,L1,Azul,1\n",
		"calendar.txt": "service_id,monday,tuesday,wednesday,thursday,friday,saturday,sunday,start_date,end_date\n" +
			"U,1,1,1,1,1,1,1,20260101,20271231\n",
		"trips.txt": "route_id,service_id,trip_id,trip_headsign,direction_id,shape_id\n" +
			"a,U,rara,Sesc Pompéia,0,\na,U,ida,Sesc Pompéia,0,s1\na,U,volta,Pq. São Domingos,1,\n" +
			"b,U,circ,Bairro,0,\nc,U,metro,Jabaquara,0,\n",
		"stop_times.txt": "trip_id,arrival_time,departure_time,stop_id,stop_sequence\n" +
			"rara,06:00:00,06:00:00,10,1\nrara,06:10:00,06:10:00,30,2\n" +
			"ida,06:00:00,06:00:00,10,1\nida,06:05:00,06:05:00,20,2\nida,06:10:00,06:10:00,30,3\n" +
			"volta,06:00:00,06:00:00,30,1\nvolta,06:10:00,06:10:00,10,2\n" +
			"circ,06:00:00,06:00:00,20,1\ncirc,06:10:00,06:10:00,20,2\n" +
			"metro,06:00:00,06:00:00,40,1\nmetro,06:10:00,06:10:00,10,2\n",
		"frequencies.txt": "trip_id,start_time,end_time,headway_secs\nida,06:00:00,10:00:00,600\n",
		"shapes.txt":      "shape_id,shape_pt_lat,shape_pt_lon,shape_pt_sequence\ns1,-23.5490,-46.7410,1\ns1,-23.5495,-46.7402,2\ns1,-23.5510,-46.7390,3\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestParadasDoGTFS(t *testing.T) {
	s := novoServidor(t)
	s.Atualizar(posicoesTeste(), time.Now())
	s.DefinirMalha(feedMalha(t))

	resp, b := pedir(t, s, "/api/paradas?bbox=-46.76,-23.56,-46.72,-23.54", false)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, b)
	}
	var c struct {
		Completo bool             `json:"completo"`
		Fonte    string           `json:"fonte"`
		Paradas  []paradaResposta `json:"paradas"`
	}
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	if !c.Completo || c.Fonte != "gtfs" {
		t.Errorf("completo %v, fonte %q", c.Completo, c.Fonte)
	}
	if len(c.Paradas) != 3 || c.Paradas[0].Codigo != 10 || c.Paradas[0].Endereco != "R. Guaicurus" {
		t.Fatalf("queria as 3 paradas de ônibus, sem a estação: %+v", c.Paradas)
	}
	if l := c.Paradas[0].Linhas; len(l) != 2 || l[0].Letreiro != "8319-10" {
		t.Errorf("a parada 10 tem a 8319-10 nos dois sentidos e não o metrô: %+v", l)
	}
	if n := s.fonte.(*fonteFalsa).chamadasParadas.Load(); n != 0 {
		t.Errorf("com o GTFS não precisa chamar a SPTrans; chamou %d vezes", n)
	}
}

func TestTrajeto(t *testing.T) {
	s := novoServidor(t)
	alvo := func(linha, destino string) string {
		return "/api/trajeto?" + url.Values{"linha": {linha}, "destino": {destino}}.Encode()
	}
	if resp, _ := pedir(t, s, alvo("8319-10", "SESC POMPÉIA"), false); resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("sem GTFS: status %d, queria 503", resp.StatusCode)
	}
	s.DefinirMalha(feedMalha(t))

	casos := []struct {
		nome, linha, destino string
		status               int
		paradas              []int
		pontos               int
	}{
		{"caminho com mais partidas, nome em maiúsculas", "8319-10", "SESC POMPÉIA", 200, []int{10, 20, 30}, 3},
		{"volta sem desenho liga as paradas", "8319-10", "PQ. SÃO DOMINGOS", 200, []int{30, 10}, 2},
		{"circular com outro nome", "1000-10", "TERM. X", 200, []int{20, 20}, 2},
		{"dois sentidos e nome desconhecido: não chuta", "8319-10", "OUTRO", 404, nil, 0},
		{"linha que não existe", "9999-10", "X", 404, nil, 0},
		{"sem destino", "8319-10", "", 400, nil, 0},
	}
	for _, c := range casos {
		resp, b := pedir(t, s, alvo(c.linha, c.destino), false)
		if resp.StatusCode != c.status {
			t.Errorf("%s: status %d, queria %d", c.nome, resp.StatusCode, c.status)
			continue
		}
		if c.status != 200 {
			continue
		}
		var r struct {
			Desenho [][2]float64      `json:"desenho"`
			Paradas []paradaDoTrajeto `json:"paradas"`
		}
		if err := json.Unmarshal(b, &r); err != nil {
			t.Fatal(err)
		}
		if len(r.Desenho) != c.pontos || len(r.Paradas) != len(c.paradas) {
			t.Errorf("%s: %d pontos e paradas %+v", c.nome, len(r.Desenho), r.Paradas)
			continue
		}
		for i, cod := range c.paradas {
			if r.Paradas[i].Codigo != cod {
				t.Errorf("%s: parada %d é %d, queria %d", c.nome, i, r.Paradas[i].Codigo, cod)
			}
		}
	}
}
