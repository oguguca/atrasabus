// Observatório do Ônibus SP
// Parte sempre da localização do usuário. Sem permissão, fora de SP ou sem
// suporte, mostra a região da Sé e diz o motivo na tela.
// Por enquanto lê window.DADOS_SIMULADOS; depois vai ler a nossa API.
(function () {
  "use strict";

  const D = window.DADOS_SIMULADOS;
  const SE = [-46.6339, -23.5503];
  const CENTRO_CIDADE = [-46.63, -23.57];
  const RAIO_SP_METROS = 45000;
  const ATUALIZA_MS = 30000; // o coletor real busca posições a cada 30 s
  const TINTA = "#172026";
  const menosMovimento = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  const celular = () => window.matchMedia("(max-width: 760px)").matches;

  const regiaoPorId = new Map(D.REGIOES.map((r) => [r.id, r]));
  const linhaPorCodigo = new Map(D.linhas.map((l) => [l.codigo, l]));
  const fmt = (n) => n.toLocaleString("pt-BR", { maximumFractionDigits: 1 });

  const estado = {
    arredores: { linhas: [], onibus: [], paradas: [], geradoEm: Date.now() },
    rodada: 0,
    centro: SE,
    ruas: null,          // trajetos tirados das ruas do mapa, quando disponíveis
    voce: null,         // { coord, precisao } quando a posição é do usuário
    local: null,         // usuario | aguardando | negado | indisponivel | fora | sem-suporte
    modo: "perto",       // perto | cidade | linha
    modoAntesDaLinha: "perto",
    parada: null,        // código da parada selecionada
    linha: null,         // código da linha aberta
    atualizadoEm: new Date(),
  };

  // ---------- Utilidades ----------

  function el(tag, attrs, ...filhos) {
    const e = document.createElement(tag);
    Object.entries(attrs || {}).forEach(([k, v]) => {
      if (k === "class") e.className = v;
      else if (k === "html") e.innerHTML = v;
      else if (k.startsWith("on")) e.addEventListener(k.slice(2), v);
      else if (v !== undefined && v !== null) e.setAttribute(k, v);
    });
    filhos.flat().forEach((f) => f !== null && f !== undefined && e.append(f));
    return e;
  }

  function luminancia(hex) {
    const [r, g, b] = [1, 3, 5].map((i) => {
      const v = parseInt(hex.slice(i, i + 2), 16) / 255;
      return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4);
    });
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
  }
  function corDoTexto(fundo) {
    const L = luminancia(fundo);
    return 1.05 / (L + 0.05) >= (L + 0.05) / (luminancia(TINTA) + 0.05) ? "#ffffff" : TINTA;
  }

  // Número da linha na cor da região. Clicável abre a tela da linha.
  function chipLinha(codigo, clicavel) {
    const l = linhaPorCodigo.get(codigo);
    const r = regiaoPorId.get(l.regiao);
    const attrs = { class: "linha", style: `background:${r.cor};color:${corDoTexto(r.cor)}` };
    if (!clicavel) return el("span", { ...attrs, title: `Linha da região ${r.nome}` }, codigo);
    return el("button", {
      ...attrs,
      type: "button",
      class: "linha linha--botao",
      "aria-label": `Ver a linha ${codigo} para ${l.destino}`,
      onclick: (e) => { e.stopPropagation(); abrirLinha(codigo); },
    }, codigo);
  }

  function metros(a, b) {
    const rad = Math.PI / 180;
    const dLat = (b[1] - a[1]) * rad;
    const dLon = (b[0] - a[0]) * rad;
    const h = Math.sin(dLat / 2) ** 2 + Math.cos(a[1] * rad) * Math.cos(b[1] * rad) * Math.sin(dLon / 2) ** 2;
    return 6371000 * 2 * Math.asin(Math.sqrt(h));
  }

  function circulo(coord, raio) {
    const pts = [];
    const mLat = 111320;
    const mLon = 111320 * Math.cos((coord[1] * Math.PI) / 180);
    for (let i = 0; i <= 48; i++) {
      const a = (i / 48) * Math.PI * 2;
      pts.push([coord[0] + (Math.cos(a) * raio) / mLon, coord[1] + (Math.sin(a) * raio) / mLat]);
    }
    return pts;
  }

  const hora = (d) => d.toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" });

  // ---------- Gráfico de faixa (menor, típica, maior espera) ----------

  const NS = "http://www.w3.org/2000/svg";
  function svg(tag, attrs) {
    const e = document.createElementNS(NS, tag);
    Object.entries(attrs).forEach(([k, v]) => e.setAttribute(k, v));
    return e;
  }

  function regua(maxEscala) {
    const pct = (m) => (m / maxEscala) * 100 + "%";
    const s = svg("svg", { role: "presentation" });
    for (let m = 0; m <= maxEscala; m += 15) {
      const t = svg("text", { x: pct(m), y: 11, "text-anchor": m === 0 ? "start" : m === maxEscala ? "end" : "middle", class: "faixa__rotulo" });
      t.textContent = m === maxEscala ? `${m} min` : String(m);
      s.append(t);
    }
    return el("div", { class: "escala", "aria-hidden": "true" }, el("span", {}), s);
  }

  function faixa(l, maxEscala) {
    const pct = (m) => (Math.min(m, maxEscala) / maxEscala) * 100 + "%";
    const f = svg("svg", { class: "faixa", "aria-hidden": "true" });
    f.append(svg("line", { class: "faixa__trilho", x1: "0%", x2: "100%", y1: 10, y2: 10 }));
    f.append(svg("rect", { class: "faixa__corpo", x: pct(l.minimo), width: pct(l.maximo - l.minimo), y: 8, height: 4, rx: 2 }));
    f.append(svg("line", { class: "faixa__prometido", x1: pct(l.prometido), x2: pct(l.prometido), y1: 2, y2: 18 }));
    f.append(svg("line", { x1: pct(l.mediana), x2: pct(l.mediana), y1: 3, y2: 17, stroke: "#ffffff", "stroke-width": 7, "stroke-linecap": "round" }));
    f.append(svg("line", { x1: pct(l.mediana), x2: pct(l.mediana), y1: 4, y2: 16, stroke: TINTA, "stroke-width": 3, "stroke-linecap": "round" }));
    return f;
  }

  // ---------- Mapa ----------

  const folha = document.querySelector(".folha");
  const mapa = new maplibregl.Map({
    container: "mapa",
    style: "https://tiles.openfreemap.org/styles/positron",
    center: SE,
    zoom: 15,
    attributionControl: { compact: true },
  });
  mapa.addControl(new maplibregl.NavigationControl({ showCompass: false }), "top-right");

  // Botão "ir para minha localização".
  const botaoLocal = el("button", {
    type: "button",
    class: "ctrl-local",
    title: "Ir para minha localização",
    "aria-label": "Ir para minha localização",
    "aria-pressed": "false",
    html: '<svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><circle cx="12" cy="12" r="4"/><path d="M12 2v3M12 19v3M2 12h3M19 12h3"/></svg>',
    onclick: () => {
      if (estado.voce) {
        if (estado.modo !== "perto") trocarModo("perto");
        voar({ center: estado.voce.coord, zoom: 16 });
      } else {
        pedirLocalizacao();
      }
    },
  });
  mapa.addControl({
    onAdd: () => el("div", { class: "maplibregl-ctrl maplibregl-ctrl-group" }, botaoLocal),
    onRemove: () => {},
  }, "top-right");

  const todasLinhas = () => D.linhas.concat(estado.arredores.linhas);
  const todosOnibus = () => D.onibus.concat(estado.arredores.onibus);

  // Distância acumulada ao longo do trajeto (metros), calculada uma vez por linha.
  function medir(l) {
    if (!l.acum) {
      l.acum = [0];
      for (let i = 1; i < l.pontos.length; i++) l.acum.push(l.acum[i - 1] + metros(l.pontos[i - 1], l.pontos[i]));
      l.comprimento = l.acum[l.acum.length - 1] || 1;
    }
    return l;
  }

  // Posição pela distância percorrida, não pelo índice do ponto: assim a
  // velocidade fica constante mesmo com pontos espaçados de forma irregular.
  function posicao(o) {
    const l = medir(linhaPorCodigo.get(o.linha));
    const alvo = o.t * l.comprimento;
    let lo = 0;
    let hi = l.acum.length - 1;
    while (hi - lo > 1) {
      const m = (lo + hi) >> 1;
      if (l.acum[m] <= alvo) lo = m; else hi = m;
    }
    const trecho = l.acum[hi] - l.acum[lo] || 1;
    const f = (alvo - l.acum[lo]) / trecho;
    const a = l.pontos[lo];
    const b = l.pontos[hi];
    return [a[0] + (b[0] - a[0]) * f, a[1] + (b[1] - a[1]) * f];
  }

  const colecao = (features) => ({ type: "FeatureCollection", features });
  const geoOnibus = () => colecao(todosOnibus().map((o) => ({
    type: "Feature",
    properties: { prefixo: o.prefixo, linha: o.linha, comboio: !!o.comboio, local: !!o.local, cor: regiaoPorId.get(linhaPorCodigo.get(o.linha).regiao).cor },
    geometry: { type: "Point", coordinates: posicao(o) },
  })));
  const geoTrajetos = () => colecao(todasLinhas().map((l) => ({
    type: "Feature",
    properties: { codigo: l.codigo },
    geometry: { type: "LineString", coordinates: l.pontos },
  })));
  const geoParadas = () => colecao(estado.arredores.paradas.map((p) => ({
    type: "Feature",
    properties: { codigo: p.codigo },
    geometry: { type: "Point", coordinates: p.coord },
  })));
  const geoVoce = () => !estado.voce ? colecao([]) : colecao([
    { type: "Feature", properties: { tipo: "precisao" }, geometry: { type: "Polygon", coordinates: [circulo(estado.voce.coord, Math.min(estado.voce.precisao, 500))] } },
    { type: "Feature", properties: { tipo: "ponto" }, geometry: { type: "Point", coordinates: estado.voce.coord } },
  ]);

  function atualizarFontes() {
    if (!mapa.getSource("onibus")) return;
    mapa.getSource("trajetos").setData(geoTrajetos());
    mapa.getSource("onibus").setData(geoOnibus());
    mapa.getSource("paradas").setData(geoParadas());
    mapa.getSource("voce").setData(geoVoce());
  }

  // Avança cada ônibus "segundos" de tempo, na velocidade dele (m/s).
  function andar(segundos) {
    todosOnibus().forEach((o) => {
      const l = medir(linhaPorCodigo.get(o.linha));
      o.t += ((o.vms * segundos) / l.comprimento) * o.sentido;
      if (o.t > 1) { o.t = 2 - o.t; o.sentido = -1; }
      if (o.t < 0) { o.t = -o.t; o.sentido = 1; }
    });
    const fonte = mapa.getSource("onibus");
    if (fonte) fonte.setData(geoOnibus());
  }

  // Opacidade dos ônibus. De perto (zoom 13,5+), só aparecem os do bairro, que
  // andam por ruas reais; os da cidade inteira ainda seguem trajetos inventados.
  // Com uma linha aberta, os ônibus das outras linhas ficam apagados.
  function opacidadeOnibus(codigo) {
    const base = codigo ? ["case", ["==", ["get", "linha"], codigo], 1, 0.18] : 1;
    const deParte = codigo ? ["any", ["get", "local"], ["==", ["get", "linha"], codigo]] : ["get", "local"];
    return ["interpolate", ["linear"], ["zoom"], 12.5, base, 13.5, ["case", deParte, base, 0]];
  }

  // Destaca uma linha no mapa (ou limpa, com null): trajeto na cor da região,
  // os outros ônibus ficam apagados.
  function destacarLinhaNoMapa(codigo) {
    if (!mapa.getLayer("trajeto-destaque")) return;
    mapa.setFilter("trajeto-destaque", ["==", ["get", "codigo"], codigo || ""]);
    const opacidade = opacidadeOnibus(codigo);
    ["onibus", "comboio"].forEach((c) => {
      mapa.setPaintProperty(c, "circle-opacity", opacidade);
      mapa.setPaintProperty(c, "circle-stroke-opacity", opacidade);
    });
    if (codigo) {
      mapa.setPaintProperty("trajeto-destaque", "line-color", regiaoPorId.get(linhaPorCodigo.get(codigo).regiao).cor);
    }
  }

  function enquadrarLinha(codigo) {
    const pts = linhaPorCodigo.get(codigo).pontos;
    const limites = pts.reduce((b, p) => b.extend(p), new maplibregl.LngLatBounds(pts[0], pts[0]));
    mapa.fitBounds(limites, { padding: 48, duration: menosMovimento ? 0 : 900 });
  }

  function marcarParadaNoMapa(codigo) {
    if (mapa.getLayer("parada-selecionada")) mapa.setFilter("parada-selecionada", ["==", ["get", "codigo"], codigo || ""]);
  }

  const voar = (opcoes) => mapa.flyTo({ ...opcoes, duration: menosMovimento ? 0 : 1100 });

  mapa.on("load", () => {
    mapa.addSource("trajetos", { type: "geojson", data: geoTrajetos() });
    mapa.addSource("onibus", { type: "geojson", data: geoOnibus() });
    mapa.addSource("paradas", { type: "geojson", data: geoParadas() });
    mapa.addSource("voce", { type: "geojson", data: geoVoce() });

    mapa.addLayer({
      id: "trajetos", type: "line", source: "trajetos",
      paint: {
        "line-color": "#8c969c",
        // De longe mostra a malha da cidade; de perto some, para não poluir o bairro.
        "line-opacity": ["interpolate", ["linear"], ["zoom"], 9, 0.45, 12, 0.2, 14, 0],
        "line-width": ["interpolate", ["linear"], ["zoom"], 9, 0.8, 15, 2.5],
      },
    });
    mapa.addLayer({
      id: "trajeto-destaque", type: "line", source: "trajetos",
      filter: ["==", ["get", "codigo"], ""],
      layout: { "line-cap": "round", "line-join": "round" },
      paint: { "line-color": TINTA, "line-width": ["interpolate", ["linear"], ["zoom"], 9, 2.5, 15, 6] },
    });
    mapa.addLayer({
      id: "voce-precisao", type: "fill", source: "voce",
      filter: ["==", ["get", "tipo"], "precisao"],
      paint: { "fill-color": "#2563eb", "fill-opacity": 0.12 },
    });
    mapa.addLayer({
      id: "paradas", type: "circle", source: "paradas",
      paint: {
        "circle-radius": ["interpolate", ["linear"], ["zoom"], 12, 2, 16, 6],
        "circle-color": "#ffffff",
        "circle-stroke-color": TINTA,
        "circle-stroke-width": 2,
      },
    });
    mapa.addLayer({
      id: "parada-selecionada", type: "circle", source: "paradas",
      filter: ["==", ["get", "codigo"], ""],
      paint: {
        "circle-radius": ["interpolate", ["linear"], ["zoom"], 12, 5, 16, 10],
        "circle-color": "#ffffff",
        "circle-stroke-color": "#2563eb",
        "circle-stroke-width": 4,
      },
    });
    mapa.addLayer({
      id: "onibus", type: "circle", source: "onibus",
      filter: ["!", ["get", "comboio"]],
      paint: {
        "circle-radius": ["interpolate", ["linear"], ["zoom"], 9, 2.5, 15, 7],
        "circle-color": ["get", "cor"],
        "circle-stroke-color": "#ffffff",
        "circle-stroke-width": 1.5,
        "circle-opacity": opacidadeOnibus(null),
        "circle-stroke-opacity": opacidadeOnibus(null),
      },
    });
    mapa.addLayer({
      id: "comboio", type: "circle", source: "onibus",
      filter: ["get", "comboio"],
      paint: {
        "circle-radius": ["interpolate", ["linear"], ["zoom"], 9, 4, 15, 9],
        "circle-color": ["get", "cor"],
        "circle-stroke-color": TINTA,
        "circle-stroke-width": 3,
        "circle-opacity": opacidadeOnibus(null),
        "circle-stroke-opacity": opacidadeOnibus(null),
      },
    });
    mapa.addSource("reais", { type: "geojson", data: colecao([]) });
    mapa.addLayer({
      id: "reais", type: "circle", source: "reais",
      layout: { visibility: "none" },
      paint: {
        "circle-radius": ["interpolate", ["linear"], ["zoom"], 9, 2, 15, 6.5],
        "circle-color": TINTA,
        "circle-stroke-color": "#ffffff",
        "circle-stroke-width": ["interpolate", ["linear"], ["zoom"], 9, 0.5, 15, 1.5],
        // Posição velha (o ônibus parou de mandar GPS) fica mais apagada.
        "circle-opacity": ["interpolate", ["linear"], ["get", "idade"], 90, 1, 240, 0.35],
      },
    });
    mapa.addLayer({
      id: "voce", type: "circle", source: "voce",
      filter: ["==", ["get", "tipo"], "ponto"],
      paint: { "circle-radius": 7, "circle-color": "#2563eb", "circle-stroke-color": "#ffffff", "circle-stroke-width": 3 },
    });

    const popup = new maplibregl.Popup({ closeButton: false, closeOnClick: false, offset: 10 });
    ["onibus", "comboio"].forEach((camada) => {
      mapa.on("mouseenter", camada, (e) => {
        mapa.getCanvas().style.cursor = "pointer";
        const p = e.features[0].properties;
        const l = linhaPorCodigo.get(p.linha);
        const comboio = p.comboio === true || p.comboio === "true";
        popup.setLngLat(e.features[0].geometry.coordinates)
          .setHTML(`<strong>${l.codigo}</strong> para ${l.destino}<br>Ônibus ${p.prefixo}, região ${regiaoPorId.get(l.regiao).nome}` +
            (comboio ? "<br><strong>Andando grudado em outro da mesma linha</strong>" : ""))
          .addTo(mapa);
      });
      mapa.on("mouseleave", camada, () => { mapa.getCanvas().style.cursor = ""; popup.remove(); });
      mapa.on("click", camada, (e) => { popup.remove(); abrirLinha(e.features[0].properties.linha); });
    });
    mapa.on("mouseenter", "reais", (e) => {
      mapa.getCanvas().style.cursor = "pointer";
      const p = e.features[0].properties;
      const v = real.veiculos.get(p.prefixo);
      if (!v) return;
      const quando = new Date(v.horario * 1000);
      popup.setLngLat(e.features[0].geometry.coordinates)
        .setHTML(`<strong>${v.linha}</strong> para ${v.destino}<br>Ônibus ${p.prefixo}, posição das ${hora(quando)}` +
          (v.acessivel ? "<br>Acessível" : ""))
        .addTo(mapa);
    });
    mapa.on("mouseleave", "reais", () => { mapa.getCanvas().style.cursor = ""; popup.remove(); });
    // Tocar num ônibus real destaca todos da mesma linha; tocar de novo limpa.
    mapa.on("click", "reais", (e) => {
      const linha = e.features[0].properties.linha;
      focarLinhaReal(real.linhaEmFoco === linha ? null : linha);
    });
    buscarReais();

    mapa.on("mouseenter", "paradas", () => { mapa.getCanvas().style.cursor = "pointer"; });
    mapa.on("mouseleave", "paradas", () => { mapa.getCanvas().style.cursor = ""; });
    mapa.on("click", "paradas", (e) => {
      if (estado.modo !== "perto") trocarModo("perto", { semVoar: true });
      selecionarParada(e.features[0].properties.codigo, { rolar: true });
    });

    // 5 passos por segundo deixam o movimento suave; com "reduzir movimento",
    // um salto a cada 30 s, no ritmo do coletor real.
    const passo = menosMovimento ? 30 : 0.2;
    setInterval(() => andar(passo), passo * 1000);
  });

  // ---------- Ônibus reais (nossa API) ----------
  // Se o site estiver sendo servido pelo nosso servidor Go, /api/posicoes
  // devolve a última posição de cada ônibus. Aí os simulados somem do mapa.
  // Servido por um servidor estático qualquer, a API não existe e tudo segue
  // simulado.

  const real = {
    ativo: false,
    veiculos: new Map(), // prefixo -> { linha, destino, horario, acessivel, de, para }
    coletadoEm: null,
    inicioAnimacao: 0,
    linhaEmFoco: null,
  };
  const ANIMACAO_MS = 1500;
  const MINUSCULAS = new Set(["de", "da", "do", "das", "dos", "e"]);

  // "TERM. PQ. D. PEDRO II" -> "Term. Pq. D. Pedro II"
  function nomeProprio(texto) {
    return texto.toLowerCase().split(" ").map((p, i) => {
      if (/^(i|ii|iii|iv|v|vi)$/.test(p)) return p.toUpperCase();
      if (i > 0 && MINUSCULAS.has(p)) return p;
      return p.charAt(0).toUpperCase() + p.slice(1);
    }).join(" ");
  }

  function bboxDaTela() {
    if (mapa.getZoom() < 11) return null; // de longe, a frota inteira
    const b = mapa.getBounds();
    const mx = (b.getEast() - b.getWest()) * 0.3;
    const my = (b.getNorth() - b.getSouth()) * 0.3;
    return [b.getWest() - mx, b.getSouth() - my, b.getEast() + mx, b.getNorth() + my].map((n) => n.toFixed(5)).join(",");
  }

  function posicaoReal(v, agora) {
    if (menosMovimento) return v.para;
    const f = Math.min(1, (agora - real.inicioAnimacao) / ANIMACAO_MS);
    const s = f * f * (3 - 2 * f); // suaviza começo e fim
    return [v.de[0] + (v.para[0] - v.de[0]) * s, v.de[1] + (v.para[1] - v.de[1]) * s];
  }

  function geoReais(agora) {
    const segundos = Date.now() / 1000;
    const feats = [];
    real.veiculos.forEach((v, prefixo) => {
      feats.push({
        type: "Feature",
        properties: { prefixo, linha: v.linha, idade: Math.round(segundos - v.horario) },
        geometry: { type: "Point", coordinates: posicaoReal(v, agora) },
      });
    });
    return colecao(feats);
  }

  function desenharReais() {
    const fonte = mapa.getSource("reais");
    if (!fonte) return;
    const agora = performance.now();
    fonte.setData(geoReais(agora));
    if (!menosMovimento && agora - real.inicioAnimacao < ANIMACAO_MS) requestAnimationFrame(desenharReais);
  }

  let buscando = false;
  async function buscarReais() {
    if (buscando || !mapa.getSource("reais")) return;
    buscando = true;
    try {
      const bbox = bboxDaTela();
      const resp = await fetch("/api/posicoes" + (bbox ? `?bbox=${bbox}` : ""), { cache: "no-store" });
      if (!resp.ok) throw new Error(`status ${resp.status}`);
      const dados = await resp.json();
      const i = Object.fromEntries(dados.campos.map((c, k) => [c, k]));

      const agora = performance.now();
      const novos = new Map();
      dados.veiculos.forEach((x) => {
        const prefixo = x[i.prefixo];
        const para = [x[i.lon], x[i.lat]];
        const antigo = real.veiculos.get(prefixo);
        novos.set(prefixo, {
          linha: x[i.linha],
          destino: nomeProprio(x[i.destino]),
          horario: x[i.horario],
          acessivel: x[i.acessivel],
          de: antigo ? posicaoReal(antigo, agora) : para,
          para,
        });
      });
      real.veiculos = novos;
      real.coletadoEm = new Date(dados.coletado_em);
      real.inicioAnimacao = agora;
      real.totalCidade = dados.total_cidade;
      if (!real.ativo) ativarReal();
      desenharReais();
      atualizarTextosReais();
    } catch (e) {
      // Sem API (site estático) ou sem coleta ainda: fica no modo simulado.
    } finally {
      buscando = false;
    }
  }

  function ativarReal() {
    real.ativo = true;
    // Ônibus e trajetos simulados saem do mapa; a tela da linha (simulada)
    // continua usando "trajeto-destaque".
    ["onibus", "comboio", "trajetos"].forEach((c) => mapa.setLayoutProperty(c, "visibility", "none"));
    mapa.setLayoutProperty("reais", "visibility", "visible");
  }

  function focarLinhaReal(linha) {
    real.linhaEmFoco = linha;
    const op = linha ? ["case", ["==", ["get", "linha"], linha], 1, 0.15] : ["interpolate", ["linear"], ["get", "idade"], 90, 1, 240, 0.35];
    mapa.setPaintProperty("reais", "circle-opacity", op);
    mapa.setPaintProperty("reais", "circle-stroke-opacity", linha ? op : 1);
  }

  const rodape = document.querySelector(".rodape");
  const frotaAgora = document.getElementById("frota-agora");
  function atualizarTextosReais() {
    if (!real.ativo) return;
    rodape.textContent =
      `Ônibus no mapa: posições reais da SPTrans, coletadas às ${hora(real.coletadoEm)}. ` +
      "Paradas, horários e rankings ainda são simulados. Sua localização não sai do seu aparelho.";
    if (real.totalCidade && frotaAgora) {
      frotaAgora.textContent = `${real.totalCidade.toLocaleString("pt-BR")} ônibus rodando agora, segundo a SPTrans.`;
    }
    atualizarPertoReal();
  }

  // Quantos ônibus reais estão a menos de 1 km de quem usa o site.
  const pertoReal = document.getElementById("perto-real");
  function atualizarPertoReal() {
    if (!real.ativo || !pertoReal) return;
    const ref = estado.voce ? estado.voce.coord : estado.centro;
    let n = 0;
    real.veiculos.forEach((v) => { if (metros(v.para, ref) <= 1000) n += 1; });
    const onde = estado.voce ? "de você" : "da Sé";
    pertoReal.textContent = n === 0
      ? `Nenhum ônibus a menos de 1 km ${onde} agora.`
      : `${n} ${n === 1 ? "ônibus" : "ônibus"} a menos de 1 km ${onde} agora.`;
  }

  let esperaMovimento = null;
  mapa.on("moveend", () => {
    clearTimeout(esperaMovimento);
    esperaMovimento = setTimeout(buscarReais, 400);
  });
  setInterval(buscarReais, 15000);

  // ---------- Ruas reais para os ônibus do bairro ----------
  // Lê as avenidas e ruas principais dos dados do próprio mapa (já baixados
  // para desenhar a tela) e emenda os pedaços em trajetos de 1 a 3 km.
  // Nada sai do navegador. Quando o GTFS da SPTrans entrar, os trajetos reais
  // das linhas substituem isto.
  function trajetosDasRuas(centro) {
    const fonte = Object.entries(mapa.getStyle().sources).find(([, s]) => s.type === "vector");
    if (!fonte) return [];
    let feicoes;
    try {
      feicoes = mapa.querySourceFeatures(fonte[0], { sourceLayer: "transportation" });
    } catch (e) {
      return [];
    }
    const CLASSES = new Set(["trunk", "primary", "secondary", "tertiary"]);
    const pedacos = [];
    feicoes.forEach((f) => {
      if (!CLASSES.has(f.properties.class) || f.properties.brunnel === "tunnel") return;
      const g = f.geometry;
      const linhas = g.type === "LineString" ? [g.coordinates] : g.type === "MultiLineString" ? g.coordinates : [];
      linhas.forEach((c) => { if (c.length >= 2) pedacos.push(c); });
    });
    if (!pedacos.length) return [];

    const chave = (p) => `${p[0].toFixed(4)},${p[1].toFixed(4)}`;
    const porPonta = new Map();
    pedacos.forEach((s, i) => {
      [[s[0], 0], [s[s.length - 1], 1]].forEach(([p, ponta]) => {
        const k = chave(p);
        if (!porPonta.has(k)) porPonta.set(k, []);
        porPonta.get(k).push({ i, ponta });
      });
    });
    const rumo = (a, b) => Math.atan2(b[1] - a[1], (b[0] - a[0]) * Math.cos((a[1] * Math.PI) / 180));
    const usados = new Set();

    // Emenda pedaços no fim do caminho, preferindo seguir reto (curvas até 60°).
    function estender(caminho, total) {
      for (let passos = 0; passos < 300 && total < 3000; passos++) {
        const fim = caminho[caminho.length - 1];
        const ant = caminho[caminho.length - 2];
        const atual = rumo(ant, fim);
        let melhor = null;
        let menorGiro = Infinity;
        (porPonta.get(chave(fim)) || []).forEach((c) => {
          if (usados.has(c.i)) return;
          const s = c.ponta === 0 ? pedacos[c.i] : pedacos[c.i].slice().reverse();
          let giro = Math.abs(rumo(s[0], s[1]) - atual);
          if (giro > Math.PI) giro = 2 * Math.PI - giro;
          if (Number.isFinite(giro) && giro < menorGiro) { menorGiro = giro; melhor = { c, s }; }
        });
        if (!melhor || menorGiro > Math.PI / 3) break;
        usados.add(melhor.c.i);
        for (let k = 1; k < melhor.s.length; k++) {
          total += metros(caminho[caminho.length - 1], melhor.s[k]);
          caminho.push(melhor.s[k]);
        }
      }
      return total;
    }

    const meio = (s) => s[Math.floor(s.length / 2)];
    const ordem = pedacos.map((s, i) => i).sort((a, b) => metros(meio(pedacos[a]), centro) - metros(meio(pedacos[b]), centro));
    const caminhos = [];
    for (const i of ordem) {
      if (caminhos.length >= 4) break;
      if (usados.has(i) || metros(meio(pedacos[i]), centro) > 900) continue;
      usados.add(i);
      let caminho = pedacos[i].slice();
      let total = 0;
      for (let k = 1; k < caminho.length; k++) total += metros(caminho[k - 1], caminho[k]);
      total = estender(caminho, total);
      caminho.reverse();
      total = estender(caminho, total);
      if (total >= 700) caminhos.push(caminho);
    }
    return caminhos;
  }

  // ---------- Folha arrastável (celular) ----------

  const alca = document.getElementById("alca");
  const ALTURAS = ["baixa", "meia", "cheia"];
  let alturaFolha = "meia";

  function pixelsDaAltura(nome) {
    const vh = window.innerHeight;
    return nome === "baixa" ? 150 : nome === "cheia" ? vh - 56 : Math.round(vh * 0.55);
  }

  function aplicarFolha(alturaPx) {
    if (celular()) {
      const px = alturaPx !== undefined ? alturaPx : pixelsDaAltura(alturaFolha);
      folha.style.setProperty("--altura-folha", px + "px");
      mapa.setPadding({ top: 0, left: 0, right: 0, bottom: Math.min(px, window.innerHeight * 0.6) });
    } else {
      folha.style.removeProperty("--altura-folha");
      mapa.setPadding({ top: 0, right: 0, bottom: 0, left: folha.offsetWidth + 12 });
    }
  }
  aplicarFolha();
  window.addEventListener("resize", () => aplicarFolha());

  function mudarAltura(nome) {
    alturaFolha = nome;
    aplicarFolha();
  }

  (function arrastar() {
    let inicioY = null;
    let inicioPx = 0;
    let moveu = false;
    function comecar(e) {
      if (!celular()) return;
      if (e.target.closest("button") && e.target !== alca && !alca.contains(e.target)) return;
      inicioY = e.clientY;
      inicioPx = folha.getBoundingClientRect().height;
      moveu = false;
      folha.classList.add("arrastando");
      e.currentTarget.setPointerCapture(e.pointerId);
    }
    function mover(e) {
      if (inicioY === null) return;
      const delta = inicioY - e.clientY;
      if (Math.abs(delta) > 4) moveu = true;
      const px = Math.max(110, Math.min(window.innerHeight - 40, inicioPx + delta));
      folha.style.setProperty("--altura-folha", px + "px");
    }
    function terminar(e) {
      if (inicioY === null) return;
      folha.classList.remove("arrastando");
      const atual = folha.getBoundingClientRect().height;
      inicioY = null;
      if (!moveu) {
        if (e.currentTarget === alca) mudarAltura(ALTURAS[(ALTURAS.indexOf(alturaFolha) + 1) % ALTURAS.length]);
        return;
      }
      const maisPerto = ALTURAS.reduce((a, b) => (Math.abs(pixelsDaAltura(b) - atual) < Math.abs(pixelsDaAltura(a) - atual) ? b : a));
      mudarAltura(maisPerto);
    }
    [alca, document.querySelector(".topo")].forEach((alvo) => {
      alvo.addEventListener("pointerdown", comecar);
      alvo.addEventListener("pointermove", mover);
      alvo.addEventListener("pointerup", terminar);
      alvo.addEventListener("pointercancel", terminar);
    });
    // Teclado: Enter/Espaço na alça troca a altura (o clique sem arrasto já faz isso).
    alca.addEventListener("keydown", (e) => {
      if (e.key === "Enter" || e.key === " ") {
        e.preventDefault();
        mudarAltura(ALTURAS[(ALTURAS.indexOf(alturaFolha) + 1) % ALTURAS.length]);
      }
    });
  })();

  // ---------- Localização ----------

  const tituloPerto = document.getElementById("titulo-perto");
  const local = document.getElementById("local");

  const MENSAGENS = {
    aguardando: "Permita o acesso à sua localização para ver os ônibus perto de você. Enquanto isso, mostrando a região da Sé.",
    negado: "Sem acesso à sua localização. Para ver os ônibus perto de você, libere a localização deste site nas configurações do navegador.",
    indisponivel: "Não deu para descobrir onde você está agora. Mostrando a região da Sé.",
    fora: "Você está fora da cidade de São Paulo. Mostrando a região da Sé.",
    "sem-suporte": "Este navegador não informa a localização. Mostrando a região da Sé.",
    inseguro: "O navegador só libera a localização em sites com https. Este endereço é http, então estamos mostrando a região da Sé.",
  };

  function mostrarEstadoLocal(situacao, precisao) {
    estado.local = situacao;
    botaoLocal.setAttribute("aria-pressed", String(situacao === "usuario"));
    local.replaceChildren();
    if (situacao === "usuario") {
      tituloPerto.textContent = "Ônibus perto de você";
      local.append(el("p", {}, `Pela sua localização, com precisão de ${Math.round(precisao)} m.`));
      return;
    }
    tituloPerto.textContent = "Ônibus perto da Sé";
    local.append(el("p", {}, MENSAGENS[situacao]));
    if (situacao === "indisponivel" || situacao === "negado") {
      local.append(el("button", { type: "button", class: "local__acao", onclick: pedirLocalizacao }, "Tentar de novo"));
    }
  }

  function carregarArredores() {
    estado.arredores.linhas.forEach((l) => linhaPorCodigo.delete(l.codigo));
    estado.arredores = D.gerarArredores(estado.centro[0], estado.centro[1], estado.rodada, estado.ruas);
    estado.arredores.linhas.forEach((l) => linhaPorCodigo.set(l.codigo, l));
    estado.atualizadoEm = new Date();
  }

  function definirCentro(coord, situacao, precisao) {
    if (estado.modo === "linha") fecharLinha({ semVoar: true });
    estado.centro = coord;
    estado.voce = situacao === "usuario" ? { coord, precisao } : null;
    estado.parada = null;
    estado.rodada = 0;
    estado.ruas = null;
    carregarArredores();
    atualizarFontes();
    marcarParadaNoMapa(null);
    mostrarEstadoLocal(situacao, precisao);
    mostrarParadas();
    if (estado.modo === "perto") voar({ center: coord, zoom: 15.5 });

    // Quando o mapa terminar de carregar o bairro, troca as curvas por ruas reais.
    const alvo = coord;
    const tentarRuas = () => {
      if (estado.centro !== alvo) return;
      const ruas = trajetosDasRuas(alvo);
      if (ruas.length < 2) return;
      estado.ruas = ruas;
      carregarArredores();
      atualizarFontes();
      mostrarParadas();
    };
    mapa.once("idle", tentarRuas);
  }

  function aoLocalizar(pos) {
    const coord = [pos.coords.longitude, pos.coords.latitude];
    if (metros(coord, SE) > RAIO_SP_METROS) {
      if (estado.local !== "fora") definirCentro(SE, "fora");
      return;
    }
    // Pequenos movimentos só mexem o ponto azul; andar mais de 300 m refaz as paradas.
    if (estado.voce && metros(coord, estado.voce.coord) < 300) {
      estado.voce = { coord, precisao: pos.coords.accuracy };
      atualizarFontes();
      return;
    }
    definirCentro(coord, "usuario", pos.coords.accuracy);
  }

  function aoFalhar(erro) {
    if (estado.voce) return; // já temos uma posição boa; mantém
    mostrarEstadoLocal(erro.code === 1 ? "negado" : "indisponivel");
  }

  let observador = null;
  function pedirLocalizacao() {
    // Fora de https (ou localhost) o navegador recusa a localização sem nem perguntar.
    if (!window.isSecureContext) { mostrarEstadoLocal("inseguro"); return; }
    if (!("geolocation" in navigator)) { mostrarEstadoLocal("sem-suporte"); return; }
    if (observador !== null) navigator.geolocation.clearWatch(observador);
    observador = navigator.geolocation.watchPosition(aoLocalizar, aoFalhar, {
      enableHighAccuracy: true,
      maximumAge: 30000,
      timeout: 20000,
    });
  }

  // ---------- Perto de você ----------

  const listaParadas = document.getElementById("paradas");
  const relogio = document.getElementById("relogio");

  // Minutos que faltam agora, descontando o tempo desde que os dados chegaram.
  function restante(min) {
    return Math.round(min - (Date.now() - estado.arredores.geradoEm) / 60000);
  }

  function tempo(min) {
    if (min <= 0) return el("span", { class: "chegada__min chegada__min--agora" }, "chegando");
    return el("span", { class: "chegada__min", html: `${min}<small>min</small>` });
  }

  function chegadasPorLinha(p) {
    const porLinha = new Map();
    p.chegadas.forEach((c) => {
      const r = restante(c.nossa);
      if (r < 0) return; // já passou
      if (!porLinha.has(c.linha)) porLinha.set(c.linha, []);
      porLinha.get(c.linha).push({ ...c, r, ro: Math.max(0, restante(c.oficial)) });
    });
    return [...porLinha.values()];
  }

  function mostrarParadas() {
    relogio.textContent = `Atualizado às ${hora(estado.atualizadoEm)}.`;
    atualizarPertoReal();
    listaParadas.replaceChildren();
    estado.arredores.paradas.slice(0, 4).forEach((p) => {
      const linhas = chegadasPorLinha(p).map((cs) => {
        const [primeira, segunda] = cs;
        const juntos = segunda && segunda.junto;
        const depois = juntos ? cs[2] : segunda;
        const filhos = [
          chipLinha(primeira.linha, true),
          el("span", { class: "chegada__destino" }, primeira.destino),
          el("span", { class: "chegada__tempo" },
            tempo(primeira.r),
            el("span", { class: "chegada__oficial" }, `SPTrans: ${primeira.ro} min`)),
        ];
        if (juntos && depois) {
          filhos.push(el("p", { class: "chegada__aviso" }, `Vêm 2 juntos, em ${primeira.r} e ${segunda.r} min. Depois deles, o próximo só em ${depois.r} min.`));
        } else if (depois) {
          filhos[1].append(el("span", { class: "chegada__oficial" }, `próximo em ${depois.r} min`));
        }
        return el("li", { class: "chegada" }, filhos);
      });

      const aPe = Math.max(1, Math.round(p.distancia / 80));
      const ativa = estado.parada === p.codigo;
      listaParadas.append(el("li", { class: "parada" + (ativa ? " parada--ativa" : ""), id: `parada-${p.codigo}` },
        el("button", {
          type: "button",
          class: "parada__cabeca",
          "aria-pressed": String(ativa),
          "aria-label": `Parada ${p.codigo}, a ${p.distancia} metros. Mostrar no mapa.`,
          onclick: () => selecionarParada(p.codigo, { voar: true }),
        },
          el("span", { class: "parada__nome" }, `Parada ${p.codigo}`),
          el("span", { class: "parada__distancia" }, `${p.distancia} m, ${aPe} min a pé`)),
        linhas.length
          ? el("ul", { class: "chegadas" }, linhas)
          : el("p", { class: "vazio" }, "Nenhum ônibus previsto nos próximos minutos.")));
    });
  }

  function selecionarParada(codigo, opcoes) {
    estado.parada = estado.parada === codigo && !opcoes.rolar ? null : codigo;
    marcarParadaNoMapa(estado.parada);
    mostrarParadas();
    const p = estado.arredores.paradas.find((x) => x.codigo === codigo);
    if (estado.parada && opcoes.voar && p) voar({ center: p.coord, zoom: 17 });
    if (estado.parada && opcoes.rolar) {
      if (celular() && alturaFolha === "baixa") mudarAltura("meia");
      const item = document.getElementById(`parada-${codigo}`);
      if (item) item.scrollIntoView({ block: "start", behavior: menosMovimento ? "auto" : "smooth" });
    }
  }

  // A cada 30 s: os minutos andam; quando as chegadas acabam, vem uma nova rodada.
  setInterval(() => {
    const decorrido = (Date.now() - estado.arredores.geradoEm) / 60000;
    if (decorrido > 20) {
      // Nova rodada inteira (linhas, ônibus e chegadas andam juntos: os
      // ônibus antigos apontam para linhas que deixam de existir).
      estado.rodada += 1;
      carregarArredores();
      atualizarFontes();
    }
    estado.atualizadoEm = new Date();
    mostrarParadas();
  }, ATUALIZA_MS);

  // ---------- Tela da linha ----------

  const detalhe = document.getElementById("linha-detalhe");

  function abrirLinha(codigo) {
    const l = linhaPorCodigo.get(codigo);
    const r = regiaoPorId.get(l.regiao);
    if (estado.modo !== "linha") estado.modoAntesDaLinha = estado.modo;
    estado.modo = "linha";
    estado.linha = codigo;
    mostrarVista("linha");

    const deLinha = todosOnibus().filter((o) => o.linha === codigo);
    const grudados = deLinha.filter((o) => o.comboio).length;
    const maxEscala = Math.max(30, Math.ceil(l.maximo / 15) * 15);
    const pertoDeVoce = estado.arredores.paradas
      .map((p) => ({ p, prox: p.chegadas.filter((c) => c.linha === codigo).map((c) => restante(c.nossa)).filter((m) => m >= 0)[0] }))
      .filter((x) => x.prox !== undefined);

    const cumpre = l.mediana <= l.prometido * 1.1;
    detalhe.replaceChildren(
      el("div", { class: "linha-detalhe__cabeca" },
        chipLinha(codigo, false),
        el("div", {},
          el("h1", { id: "titulo-linha" }, `Para ${l.destino}`),
          el("p", {}, `Sai de ${l.origem}. Região ${r.nome}.`))),
      el("p", { class: "linha-detalhe__promessa", html: `Promete um ônibus a cada <b>${l.prometido} min</b>.` }),
      el("p", { class: "linha-detalhe__real" },
        `Hoje a espera foi de ${l.minimo} a ${l.maximo} min, e o normal foi ${fmt(l.mediana)} min. ` +
        (cumpre ? "Na maior parte do tempo, cumpre o prometido." : "Na maior parte do tempo, faz esperar mais do que promete.")),
      regua(maxEscala),
      faixa(l, maxEscala),
      el("p", { class: "linha-detalhe__agora" },
        `Agora: ${deLinha.length} ônibus rodando` + (grudados ? `, ${grudados} deles andando grudados.` : ".")),
      pertoDeVoce.length ? el("h2", {}, estado.voce ? "Nas paradas perto de você" : "Nas paradas perto da Sé") : null,
      pertoDeVoce.length ? el("ul", { class: "perto-linha" }, pertoDeVoce.map(({ p, prox }) =>
        el("li", {},
          el("button", { type: "button", onclick: () => { fecharLinha({ semVoar: true }); selecionarParada(p.codigo, { voar: true, rolar: true }); } },
            `Parada ${p.codigo}, ${p.distancia} m`),
          el("span", {}, prox === 0 ? "chegando" : `${prox} min`)))) : null);

    destacarLinhaNoMapa(codigo);
    enquadrarLinha(codigo);
    folha.scrollTop = 0;
    if (celular() && alturaFolha === "baixa") mudarAltura("meia");
    document.getElementById("voltar").focus({ preventScroll: true });
  }

  function fecharLinha(opcoes) {
    estado.linha = null;
    destacarLinhaNoMapa(null);
    trocarModo(estado.modoAntesDaLinha, opcoes);
  }
  document.getElementById("voltar").addEventListener("click", () => fecharLinha({}));
  document.addEventListener("keydown", (e) => {
    if (e.key !== "Escape") return;
    if (estado.modo === "linha") fecharLinha({});
    else if (real.linhaEmFoco) focarLinhaReal(null);
  });

  // ---------- A cidade ----------

  const dica = document.getElementById("dica");
  function mostrarDica(texto, x, y) {
    dica.textContent = texto;
    dica.hidden = false;
    dica.style.left = Math.min(x + 12, window.innerWidth - dica.offsetWidth - 8) + "px";
    dica.style.top = y + 16 + "px";
  }
  const esconderDica = () => { dica.hidden = true; };

  function tabela(cabecalho, linhas, numericas) {
    return el("table", {},
      el("thead", {}, el("tr", {}, cabecalho.map((c, i) => el("th", { class: numericas.includes(i) ? "num" : "" }, c)))),
      el("tbody", {}, linhas.map((cols) => el("tr", {}, cols.map((c, i) => el("td", { class: numericas.includes(i) ? "num" : "" }, String(c)))))));
  }

  function montarCidade() {
    const top = [...D.linhas].sort((a, b) => b.irregularidade - a.irregularidade).slice(0, 10);
    const maxEscala = Math.ceil(Math.max(...top.map((l) => l.maximo)) / 15) * 15;

    const ranking = document.getElementById("ranking");
    ranking.append(regua(maxEscala));
    top.forEach((l) => {
      const texto = `Espera normal ${fmt(l.mediana)} min. Menor ${l.minimo}, maior ${l.maximo}. Promete a cada ${l.prometido} min.`;
      ranking.append(el("button", {
        type: "button",
        class: "ranking-item",
        "aria-label": `Linha ${l.codigo} para ${l.destino}. ${texto} Ver a linha.`,
        onclick: () => { esconderDica(); abrirLinha(l.codigo); },
        onmousemove: (e) => mostrarDica(texto, e.clientX, e.clientY),
        onmouseleave: esconderDica,
        onblur: esconderDica,
      },
        chipLinha(l.codigo, false),
        el("span", { class: "ranking-item__dados" },
          el("span", { class: "ranking-item__frase", html: `Promete <b>${l.prometido} min</b>, hoje de ${l.minimo} a ${l.maximo}` }),
          faixa(l, maxEscala))));
    });
    document.getElementById("tabela-linhas").append(tabela(
      ["Linha", "Destino", "Promete (min)", "Menor", "Normal", "Maior"],
      top.map((l) => [l.codigo, l.destino, l.prometido, l.minimo, fmt(l.mediana), l.maximo]),
      [2, 3, 4, 5]));

    const comboios = document.getElementById("comboios");
    D.comboios.forEach((c) => {
      comboios.append(el("li", {},
        el("button", {
          type: "button",
          class: "comboio",
          onclick: () => {
            abrirLinha(c.linha);
            const o = D.onibus.find((x) => x.prefixo === c.prefixos[0]);
            voar({ center: posicao(o), zoom: 15 });
          },
        },
          chipLinha(c.linha, false),
          el("span", {},
            `${c.quantidade} ônibus a ${c.distanciaMetros} m um do outro`,
            el("span", { class: "comboio__onde" }, `${c.rua}, juntos há ${c.minutosJuntos} min`)))));
    });

    const regioes = [...D.regioes].sort((a, b) => b.excessoMedio - a.excessoMedio);
    const maxExcesso = Math.max(...regioes.map((r) => r.excessoMedio)) || 1;
    const listaRegioes = document.getElementById("regioes");
    regioes.forEach((r) => {
      listaRegioes.append(el("li", { class: "regiao" },
        el("span", { class: "regiao__nome" }, r.nome),
        el("span", { class: "regiao__barra" },
          el("span", { class: "regiao__preenchimento", style: `width:${(r.excessoMedio / maxExcesso) * 100}%;background:${r.cor}` })),
        el("span", { class: "regiao__valor" }, `+${fmt(r.excessoMedio)} min`)));
    });
    document.getElementById("tabela-regioes").append(tabela(
      ["Região", "Linhas", "Maior espera além do prometido (min)", "Pior linha"],
      regioes.map((r) => [r.nome, r.linhas, fmt(r.excessoMedio), r.pior]),
      [1, 2]));
  }

  // ---------- Modos ----------

  const botaoPerto = document.getElementById("modo-perto");
  const botaoCidade = document.getElementById("modo-cidade");

  function mostrarVista(nome) {
    ["perto", "cidade", "linha"].forEach((v) => { document.getElementById(`vista-${v}`).hidden = v !== nome; });
    botaoPerto.setAttribute("aria-pressed", String(nome === "perto"));
    botaoCidade.setAttribute("aria-pressed", String(nome === "cidade"));
  }

  function trocarModo(novo, opcoes) {
    opcoes = opcoes || {};
    if (estado.modo === "linha" && novo !== "linha") {
      estado.linha = null;
      destacarLinhaNoMapa(null);
    }
    estado.modo = novo;
    mostrarVista(novo);
    folha.scrollTop = 0;
    esconderDica();
    if (opcoes.semVoar) return;
    if (novo === "perto") voar({ center: estado.centro, zoom: 15.5 });
    else voar({ center: CENTRO_CIDADE, zoom: 10.2 });
  }
  botaoPerto.addEventListener("click", () => trocarModo("perto"));
  botaoCidade.addEventListener("click", () => trocarModo("cidade"));

  // ---------- Início ----------

  montarCidade();

  // Para testar sem GPS: ?lat=-23.56&lon=-46.65 simula a posição do usuário.
  const params = new URLSearchParams(location.search);
  const latTeste = parseFloat(params.get("lat"));
  const lonTeste = parseFloat(params.get("lon"));
  if (!Number.isNaN(latTeste) && !Number.isNaN(lonTeste)) {
    aoLocalizar({ coords: { latitude: latTeste, longitude: lonTeste, accuracy: 25 } });
  } else {
    definirCentro(SE, "aguardando");
    pedirLocalizacao();
  }
})();
