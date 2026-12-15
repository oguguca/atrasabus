// Package gtfs lê o GTFS (linhas, paradas, trajetos e horários oficiais) e
// monta uma estrutura própria para calcular rotas.
//
// A SPTrans descreve a maior parte das viagens por frequência
// (frequencies.txt): uma viagem modelo com os tempos entre paradas e faixas
// do dia com "um ônibus a cada N segundos". Aqui cada viagem modelo vira um
// Padrao (sequência de paradas + tempos relativos) com a lista de horários
// de saída do ponto inicial, já expandida.
package gtfs

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Parada é um ponto de embarque (stops.txt).
type Parada struct {
	ID        string
	Nome      string
	Descricao string
	Lat, Lon  float64
}

// Linha é uma rota do GTFS (routes.txt).
type Linha struct {
	ID       string
	Curto    string // route_short_name, ex.: "8000-10" ou "L1"
	Longo    string // route_long_name
	Tipo     int    // route_type: 1 metrô, 2 trem, 3 ônibus...
	Cor      string // route_color, sem "#"
	CorTexto string
}

// Modo devolve "metro", "trem", "onibus" ou "outro".
func (l Linha) Modo() string {
	switch l.Tipo {
	case 1, 400, 401, 402:
		return "metro"
	case 2, 100, 101, 102, 103, 106, 109:
		return "trem"
	case 3, 700, 701, 702, 704, 715, 800:
		return "onibus"
	}
	return "outro"
}

// Saida é um horário de saída do ponto inicial de um padrão, em segundos
// desde a meia-noite do dia de serviço (pode passar de 24 h, como no GTFS).
type Saida struct {
	Inicio  int32
	Servico string
}

// Padrao é uma sequência fixa de paradas com os mesmos tempos entre elas.
type Padrao struct {
	Linha   int    // índice em Feed.Linhas
	Destino string // trip_headsign
	Sentido int    // direction_id
	Forma   string // shape_id
	Paradas []int  // índices em Feed.Paradas
	Chegada []int32
	Partida []int32 // segundos depois da saída do ponto inicial
	Saidas  []Saida // ordenadas por Inicio
}

// Ponto de um trajeto desenhado (shapes.txt).
type Ponto struct{ Lat, Lon float32 }

type diasServico struct {
	semana        [7]bool // domingo = 0, como time.Weekday
	inicio, fim   string  // AAAAMMDD
	temCalendario bool
}

// Feed é o GTFS carregado.
type Feed struct {
	Paradas []Parada
	Linhas  []Linha
	Padroes []Padrao
	Formas  map[string][]Ponto

	indiceParada map[string]int
	servicos     map[string]diasServico
	excecoes     map[string]map[string]bool // data AAAAMMDD -> serviço -> ativo?
}

// Nomes devolve os nomes de lugares que aparecem no GTFS: paradas, linhas e
// destinos. Serve de dicionário para corrigir erros de digitação.
func (f *Feed) Nomes() []string {
	nomes := make([]string, 0, 2*len(f.Paradas)+len(f.Linhas)+len(f.Padroes))
	for _, p := range f.Paradas {
		nomes = append(nomes, p.Nome, p.Descricao)
	}
	for _, l := range f.Linhas {
		nomes = append(nomes, l.Longo)
	}
	for _, p := range f.Padroes {
		nomes = append(nomes, p.Destino)
	}
	return nomes
}

// IndiceParada devolve o índice da parada com esse stop_id.
func (f *Feed) IndiceParada(id string) (int, bool) {
	i, ok := f.indiceParada[id]
	return i, ok
}

// ServicosAtivos devolve os service_id que rodam no dia (data local).
func (f *Feed) ServicosAtivos(dia time.Time) map[string]bool {
	data := dia.Format("20060102")
	ativos := make(map[string]bool)
	for id, s := range f.servicos {
		if s.temCalendario && s.semana[dia.Weekday()] && data >= s.inicio && data <= s.fim {
			ativos[id] = true
		}
	}
	for id, ativo := range f.excecoes[data] {
		if ativo {
			ativos[id] = true
		} else {
			delete(ativos, id)
		}
	}
	return ativos
}

// Carregar lê o GTFS de um arquivo .zip.
func Carregar(caminho string) (*Feed, error) {
	z, err := zip.OpenReader(caminho)
	if err != nil {
		return nil, fmt.Errorf("abrindo GTFS: %w", err)
	}
	defer z.Close()
	return LerZip(&z.Reader)
}

// DeTextos monta um Feed a partir do conteúdo dos arquivos (nome -> CSV).
// Serve para testes e para GTFS pequenos montados à mão.
func DeTextos(arquivos map[string]string) (*Feed, error) {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for nome, conteudo := range arquivos {
		a, err := w.Create(nome)
		if err != nil {
			return nil, err
		}
		if _, err := io.WriteString(a, conteudo); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	z, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		return nil, err
	}
	return LerZip(z)
}

// LerZip lê o GTFS de um zip já aberto.
func LerZip(z *zip.Reader) (*Feed, error) {
	arquivos := make(map[string]*zip.File)
	for _, a := range z.File {
		// Alguns GTFS vêm com os arquivos dentro de uma pasta.
		nome := a.Name
		if i := strings.LastIndex(nome, "/"); i >= 0 {
			nome = nome[i+1:]
		}
		arquivos[nome] = a
	}

	f := &Feed{
		Formas:       make(map[string][]Ponto),
		indiceParada: make(map[string]int),
		servicos:     make(map[string]diasServico),
		excecoes:     make(map[string]map[string]bool),
	}
	for _, passo := range []struct {
		nome        string
		obrigatorio bool
		ler         func(*tabela) error
	}{
		{"stops.txt", true, f.lerParadas},
		{"routes.txt", true, f.lerLinhas},
		{"calendar.txt", false, f.lerCalendario},
		{"calendar_dates.txt", false, f.lerExcecoes},
		{"shapes.txt", false, f.lerFormas},
	} {
		if err := lerArquivo(arquivos, passo.nome, passo.obrigatorio, passo.ler); err != nil {
			return nil, err
		}
	}

	viagens := make(map[string]*viagem)
	if err := lerArquivo(arquivos, "trips.txt", true, func(t *tabela) error { return f.lerViagens(t, viagens) }); err != nil {
		return nil, err
	}
	if err := lerArquivo(arquivos, "stop_times.txt", true, func(t *tabela) error { return f.lerHorarios(t, viagens) }); err != nil {
		return nil, err
	}
	if err := lerArquivo(arquivos, "frequencies.txt", false, func(t *tabela) error { return lerFrequencias(t, viagens) }); err != nil {
		return nil, err
	}
	f.montarPadroes(viagens)
	return f, nil
}

func lerArquivo(arquivos map[string]*zip.File, nome string, obrigatorio bool, ler func(*tabela) error) error {
	a, ok := arquivos[nome]
	if !ok {
		if obrigatorio {
			return fmt.Errorf("GTFS sem %s", nome)
		}
		return nil
	}
	r, err := a.Open()
	if err != nil {
		return fmt.Errorf("abrindo %s: %w", nome, err)
	}
	defer r.Close()
	t, err := novaTabela(r)
	if err != nil {
		return fmt.Errorf("%s: %w", nome, err)
	}
	if err := ler(t); err != nil {
		return fmt.Errorf("%s: %w", nome, err)
	}
	return nil
}

// tabela lê um CSV do GTFS pelo nome das colunas.
type tabela struct {
	r       *csv.Reader
	colunas map[string]int
	linha   []string
}

func novaTabela(r io.Reader) (*tabela, error) {
	c := csv.NewReader(r)
	c.LazyQuotes = true
	c.FieldsPerRecord = -1
	c.ReuseRecord = true
	cab, err := c.Read()
	if err != nil {
		return nil, fmt.Errorf("lendo cabeçalho: %w", err)
	}
	t := &tabela{r: c, colunas: make(map[string]int)}
	for i, nome := range cab {
		nome = strings.TrimSpace(strings.TrimPrefix(nome, "\ufeff"))
		t.colunas[nome] = i
	}
	return t, nil
}

func (t *tabela) proxima() (bool, error) {
	l, err := t.r.Read()
	if errors.Is(err, io.EOF) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	t.linha = l
	return true, nil
}

func (t *tabela) texto(coluna string) string {
	i, ok := t.colunas[coluna]
	if !ok || i >= len(t.linha) {
		return ""
	}
	return strings.TrimSpace(t.linha[i])
}

func (t *tabela) exige(colunas ...string) error {
	for _, c := range colunas {
		if _, ok := t.colunas[c]; !ok {
			return fmt.Errorf("falta a coluna %s", c)
		}
	}
	return nil
}

func (f *Feed) lerParadas(t *tabela) error {
	if err := t.exige("stop_id", "stop_lat", "stop_lon"); err != nil {
		return err
	}
	for {
		ok, err := t.proxima()
		if err != nil || !ok {
			return err
		}
		lat, err1 := strconv.ParseFloat(t.texto("stop_lat"), 64)
		lon, err2 := strconv.ParseFloat(t.texto("stop_lon"), 64)
		if err1 != nil || err2 != nil {
			continue // parada sem coordenada não serve para rota
		}
		id := t.texto("stop_id")
		f.indiceParada[id] = len(f.Paradas)
		f.Paradas = append(f.Paradas, Parada{
			ID: id, Nome: t.texto("stop_name"), Descricao: t.texto("stop_desc"), Lat: lat, Lon: lon,
		})
	}
}

func (f *Feed) lerLinhas(t *tabela) error {
	if err := t.exige("route_id", "route_type"); err != nil {
		return err
	}
	for {
		ok, err := t.proxima()
		if err != nil || !ok {
			return err
		}
		tipo, _ := strconv.Atoi(t.texto("route_type"))
		f.Linhas = append(f.Linhas, Linha{
			ID: t.texto("route_id"), Curto: t.texto("route_short_name"), Longo: t.texto("route_long_name"),
			Tipo: tipo, Cor: t.texto("route_color"), CorTexto: t.texto("route_text_color"),
		})
	}
}

func (f *Feed) lerCalendario(t *tabela) error {
	dias := []string{"sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday"}
	if err := t.exige(append([]string{"service_id", "start_date", "end_date"}, dias...)...); err != nil {
		return err
	}
	for {
		ok, err := t.proxima()
		if err != nil || !ok {
			return err
		}
		s := diasServico{inicio: t.texto("start_date"), fim: t.texto("end_date"), temCalendario: true}
		for i, d := range dias {
			s.semana[i] = t.texto(d) == "1"
		}
		f.servicos[t.texto("service_id")] = s
	}
}

func (f *Feed) lerExcecoes(t *tabela) error {
	if err := t.exige("service_id", "date", "exception_type"); err != nil {
		return err
	}
	for {
		ok, err := t.proxima()
		if err != nil || !ok {
			return err
		}
		data := t.texto("date")
		if f.excecoes[data] == nil {
			f.excecoes[data] = make(map[string]bool)
		}
		f.excecoes[data][t.texto("service_id")] = t.texto("exception_type") == "1"
	}
}

func (f *Feed) lerFormas(t *tabela) error {
	if err := t.exige("shape_id", "shape_pt_lat", "shape_pt_lon", "shape_pt_sequence"); err != nil {
		return err
	}
	type pontoSeq struct {
		seq int
		p   Ponto
	}
	porForma := make(map[string][]pontoSeq)
	for {
		ok, err := t.proxima()
		if err != nil {
			return err
		}
		if !ok {
			break
		}
		lat, err1 := strconv.ParseFloat(t.texto("shape_pt_lat"), 32)
		lon, err2 := strconv.ParseFloat(t.texto("shape_pt_lon"), 32)
		seq, err3 := strconv.Atoi(t.texto("shape_pt_sequence"))
		if err1 != nil || err2 != nil || err3 != nil {
			continue
		}
		id := t.texto("shape_id")
		porForma[id] = append(porForma[id], pontoSeq{seq, Ponto{float32(lat), float32(lon)}})
	}
	for id, ps := range porForma {
		sort.Slice(ps, func(i, j int) bool { return ps[i].seq < ps[j].seq })
		pts := make([]Ponto, len(ps))
		for i, p := range ps {
			pts[i] = p.p
		}
		f.Formas[id] = pts
	}
	return nil
}

type paradaNaViagem struct {
	seq              int
	parada           int
	chegada, partida int32
}

type viagem struct {
	linha       int
	servico     string
	destino     string
	sentido     int
	forma       string
	paradas     []paradaNaViagem
	frequencias [][3]int32 // início, fim, intervalo
}

func (f *Feed) lerViagens(t *tabela, viagens map[string]*viagem) error {
	if err := t.exige("route_id", "service_id", "trip_id"); err != nil {
		return err
	}
	linhaPorID := make(map[string]int, len(f.Linhas))
	for i, l := range f.Linhas {
		linhaPorID[l.ID] = i
	}
	for {
		ok, err := t.proxima()
		if err != nil || !ok {
			return err
		}
		li, ok := linhaPorID[t.texto("route_id")]
		if !ok {
			continue
		}
		sentido, _ := strconv.Atoi(t.texto("direction_id"))
		viagens[t.texto("trip_id")] = &viagem{
			linha: li, servico: t.texto("service_id"), destino: t.texto("trip_headsign"),
			sentido: sentido, forma: t.texto("shape_id"),
		}
	}
}

func (f *Feed) lerHorarios(t *tabela, viagens map[string]*viagem) error {
	if err := t.exige("trip_id", "stop_id", "stop_sequence"); err != nil {
		return err
	}
	for {
		ok, err := t.proxima()
		if err != nil || !ok {
			return err
		}
		v, ok := viagens[t.texto("trip_id")]
		if !ok {
			continue
		}
		p, ok := f.indiceParada[t.texto("stop_id")]
		if !ok {
			continue
		}
		seq, _ := strconv.Atoi(t.texto("stop_sequence"))
		chegada, okC := Segundos(t.texto("arrival_time"))
		partida, okP := Segundos(t.texto("departure_time"))
		switch {
		case !okC && !okP:
			chegada, partida = -1, -1 // sem horário: interpolado depois
		case !okC:
			chegada = partida
		case !okP:
			partida = chegada
		}
		v.paradas = append(v.paradas, paradaNaViagem{seq, p, chegada, partida})
	}
}

func lerFrequencias(t *tabela, viagens map[string]*viagem) error {
	if err := t.exige("trip_id", "start_time", "end_time", "headway_secs"); err != nil {
		return err
	}
	for {
		ok, err := t.proxima()
		if err != nil || !ok {
			return err
		}
		v, ok := viagens[t.texto("trip_id")]
		if !ok {
			continue
		}
		ini, ok1 := Segundos(t.texto("start_time"))
		fim, ok2 := Segundos(t.texto("end_time"))
		h, err := strconv.Atoi(t.texto("headway_secs"))
		if !ok1 || !ok2 || err != nil || h <= 0 || fim <= ini {
			continue
		}
		v.frequencias = append(v.frequencias, [3]int32{ini, fim, int32(h)})
	}
}

func (f *Feed) montarPadroes(viagens map[string]*viagem) {
	indice := make(map[string]int)
	var chave strings.Builder
	for _, v := range viagens {
		if len(v.paradas) < 2 {
			continue
		}
		sort.Slice(v.paradas, func(i, j int) bool { return v.paradas[i].seq < v.paradas[j].seq })
		if !interpolar(v.paradas) {
			continue
		}
		base := v.paradas[0].partida
		chave.Reset()
		fmt.Fprintf(&chave, "%d|%d|%s|%s", v.linha, v.sentido, v.destino, v.forma)
		for _, p := range v.paradas {
			fmt.Fprintf(&chave, "|%d:%d:%d", p.parada, p.chegada-base, p.partida-base)
		}
		k := chave.String()
		pi, ok := indice[k]
		if !ok {
			pi = len(f.Padroes)
			indice[k] = pi
			pad := Padrao{Linha: v.linha, Destino: v.destino, Sentido: v.sentido, Forma: v.forma}
			for _, p := range v.paradas {
				pad.Paradas = append(pad.Paradas, p.parada)
				pad.Chegada = append(pad.Chegada, p.chegada-base)
				pad.Partida = append(pad.Partida, p.partida-base)
			}
			f.Padroes = append(f.Padroes, pad)
		}
		pad := &f.Padroes[pi]
		if len(v.frequencias) == 0 {
			pad.Saidas = append(pad.Saidas, Saida{Inicio: base, Servico: v.servico})
			continue
		}
		// Viagem modelo: os horários reais saem das faixas de frequência.
		for _, fr := range v.frequencias {
			for s := fr[0]; s < fr[1]; s += fr[2] {
				pad.Saidas = append(pad.Saidas, Saida{Inicio: s, Servico: v.servico})
			}
		}
	}
	for i := range f.Padroes {
		s := f.Padroes[i].Saidas
		sort.Slice(s, func(a, b int) bool { return s[a].Inicio < s[b].Inicio })
	}
}

// interpolar preenche horários que faltam entre duas paradas com horário,
// proporcionalmente à posição na sequência. Devolve false se a primeira ou
// a última parada não tiverem horário.
func interpolar(ps []paradaNaViagem) bool {
	if ps[0].partida < 0 || ps[len(ps)-1].chegada < 0 {
		return false
	}
	ultimo := 0
	for i := 1; i < len(ps); i++ {
		if ps[i].chegada < 0 {
			continue
		}
		for j := ultimo + 1; j < i; j++ {
			fr := float64(j-ultimo) / float64(i-ultimo)
			t := ps[ultimo].partida + int32(fr*float64(ps[i].chegada-ps[ultimo].partida))
			ps[j].chegada, ps[j].partida = t, t
		}
		ultimo = i
	}
	return true
}

// Segundos converte "HH:MM:SS" (HH pode passar de 23) em segundos.
func Segundos(s string) (int32, bool) {
	partes := strings.Split(strings.TrimSpace(s), ":")
	if len(partes) != 3 {
		return 0, false
	}
	var n [3]int
	for i, p := range partes {
		v, err := strconv.Atoi(p)
		if err != nil || v < 0 {
			return 0, false
		}
		n[i] = v
	}
	if n[1] > 59 || n[2] > 59 {
		return 0, false
	}
	return int32(n[0]*3600 + n[1]*60 + n[2]), true
}
