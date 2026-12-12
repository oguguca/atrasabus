// Observatório do Ônibus SP
// Parte sempre da localização do usuário. Sem permissão, fora de SP ou sem
// suporte, mostra a região da Sé e diz o motivo na tela.
// Por enquanto lê window.DADOS_SIMULADOS; depois vai ler a nossa API.
(function () {
  "use strict";

  const D = window.DADOS_SIMULADOS;
  const SE = [-46.6339, -23.5503];
  const RAIO_SP_METROS = 45000;
  const menosMovimento = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  const celular = () => window.matchMedia("(max-width: 760px)").matches;

  const regiaoPorId = new Map(D.REGIOES.map((r) => [r.id, r]));
  const linhaPorCodigo = new Map(D.linhas.map((l) => [l.codigo, l]));
  const fmt = (n) => n.toLocaleString("pt-BR", { maximumFractionDigits: 1 });

  let arredores = { linhas: [], onibus: [], paradas: [] };
  let centro = SE;
  let voce = null; // { coord, precisao } quando a localização é do usuário
  let modo = "perto";

  // ---------- Utilidades ----------

  function el(tag, attrs, ...filhos) {
    const e = document.createElement(tag);
    Object.entries(attrs || {}).forEach(([k, v]) => {
      if (k === "class") e.className = v;
      else if (k === "html") e.innerHTML = v;
      else if (k.startsWith("on")) e.addEventListener(k.slice(2), v);
      else e.setAttribute(k, v);
    });
    filhos.flat().forEach((f) => e.append(f));
    return e;
  }

  function luminancia(hex) {
    const [r, g, b] = [1, 3, 5].map((i) => {
      const v = parseInt(hex.slice(i, i + 2), 16) / 255;
      return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4);
    });
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
  }
  const TINTA = "#172026";
  function corDoTexto(fundo) {
    const L = luminancia(fundo);
    const comBranco = 1.05 / (L + 0.05);
    const comTinta = (L + 0.05) / (luminancia(TINTA) + 0.05);
    return comBranco >= comTinta ? "#ffffff" : TINTA;
  }

  function chipLinha(codigo) {
    const l = linhaPorCodigo.get(codigo);
    const r = regiaoPorId.get(l.regiao);
    return el("span", { class: "linha", style: `background:${r.cor};color:${corDoTexto(r.cor)}`, title: `Linha da região ${r.nome}` }, codigo);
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

  function ajustarMargens() {
    mapa.setPadding(celular()
      ? { top: 0, left: 0, right: 0, bottom: Math.round(window.innerHeight * 0.62) }
      : { top: 0, right: 0, bottom: 0, left: folha.offsetWidth + 12 });
  }
  ajustarMargens();
  window.addEventListener("resize", ajustarMargens);

  const todasLinhas = () => D.linhas.concat(arredores.linhas);
  const todosOnibus = () => D.onibus.concat(arredores.onibus);

  function posicao(o) {
    const pts = linhaPorCodigo.get(o.linha).pontos;
    const x = o.t * (pts.length - 1);
    const i = Math.min(Math.floor(x), pts.length - 2);
    const f = x - i;
    return [pts[i][0] + (pts[i + 1][0] - pts[i][0]) * f, pts[i][1] + (pts[i + 1][1] - pts[i][1]) * f];
  }

  const colecao = (features) => ({ type: "FeatureCollection", features });

  function geoOnibus() {
    return colecao(todosOnibus().map((o) => {
      const l = linhaPorCodigo.get(o.linha);
      return {
        type: "Feature",
        properties: { prefixo: o.prefixo, linha: o.linha, comboio: !!o.comboio, cor: regiaoPorId.get(l.regiao).cor },
        geometry: { type: "Point", coordinates: posicao(o) },
      };
    }));
  }
  function geoTrajetos() {
    return colecao(todasLinhas().map((l) => ({
      type: "Feature",
      properties: { codigo: l.codigo },
      geometry: { type: "LineString", coordinates: l.pontos },
    })));
  }
  function geoParadas() {
    return colecao(arredores.paradas.map((p) => ({
      type: "Feature",
      properties: { codigo: p.codigo },
      geometry: { type: "Point", coordinates: p.coord },
    })));
  }
  function geoVoce() {
    if (!voce) return colecao([]);
    return colecao([
      { type: "Feature", properties: { tipo: "precisao" }, geometry: { type: "Polygon", coordinates: [circulo(voce.coord, Math.min(voce.precisao, 500))] } },
      { type: "Feature", properties: { tipo: "ponto" }, geometry: { type: "Point", coordinates: voce.coord } },
    ]);
  }

  function atualizarFontes() {
    if (!mapa.getSource("onibus")) return;
    mapa.getSource("trajetos").setData(geoTrajetos());
    mapa.getSource("onibus").setData(geoOnibus());
    mapa.getSource("paradas").setData(geoParadas());
    mapa.getSource("voce").setData(geoVoce());
  }

  function andar() {
    todosOnibus().forEach((o) => {
      o.t += o.velocidade * o.sentido * (menosMovimento ? 30 : 1);
      if (o.t > 1) { o.t = 2 - o.t; o.sentido = -1; }
      if (o.t < 0) { o.t = -o.t; o.sentido = 1; }
    });
    const fonte = mapa.getSource("onibus");
    if (fonte) fonte.setData(geoOnibus());
  }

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
      paint: { "line-color": TINTA, "line-width": 3 },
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
      id: "onibus", type: "circle", source: "onibus",
      filter: ["!", ["get", "comboio"]],
      paint: {
        "circle-radius": ["interpolate", ["linear"], ["zoom"], 9, 2.5, 15, 7],
        "circle-color": ["get", "cor"],
        "circle-stroke-color": "#ffffff",
        "circle-stroke-width": 1.5,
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
    });

    setInterval(andar, menosMovimento ? 30000 : 1000);
  });

  function destacarLinha(codigo) {
    if (!mapa.getLayer("trajeto-destaque")) return;
    mapa.setFilter("trajeto-destaque", ["==", ["get", "codigo"], codigo || ""]);
    if (!codigo) return;
    const pts = linhaPorCodigo.get(codigo).pontos;
    const limites = pts.reduce((b, p) => b.extend(p), new maplibregl.LngLatBounds(pts[0], pts[0]));
    mapa.fitBounds(limites, { padding: 48, duration: menosMovimento ? 0 : 900 });
  }

  const voar = (opcoes) => mapa.flyTo({ ...opcoes, duration: menosMovimento ? 0 : 1100 });

  // ---------- Localização ----------

  const tituloPerto = document.getElementById("titulo-perto");
  const local = document.getElementById("local");

  const MENSAGENS = {
    aguardando: "Permita o acesso à sua localização para ver os ônibus perto de você. Enquanto isso, mostrando a região da Sé.",
    negado: "Sem acesso à sua localização. Para ver os ônibus perto de você, libere a localização deste site nas configurações do navegador.",
    indisponivel: "Não deu para descobrir onde você está agora. Mostrando a região da Sé.",
    fora: "Você está fora da cidade de São Paulo. Mostrando a região da Sé.",
    "sem-suporte": "Este navegador não informa a localização. Mostrando a região da Sé.",
  };

  let estadoAtual = null;
  function mostrarEstado(estado, precisao) {
    estadoAtual = estado;
    local.replaceChildren();
    if (estado === "usuario") {
      tituloPerto.textContent = "Ônibus perto de você";
      local.append(el("p", {}, `Pela sua localização, com precisão de ${Math.round(precisao)} m.`));
      return;
    }
    tituloPerto.textContent = "Ônibus perto da Sé";
    local.append(el("p", {}, MENSAGENS[estado]));
    if (estado === "indisponivel" || estado === "negado") {
      local.append(el("button", { type: "button", class: "local__acao", onclick: pedirLocalizacao }, "Tentar de novo"));
    }
  }

  function definirCentro(coord, estado, precisao) {
    arredores.linhas.forEach((l) => linhaPorCodigo.delete(l.codigo));
    centro = coord;
    voce = estado === "usuario" ? { coord, precisao } : null;
    arredores = D.gerarArredores(coord[0], coord[1]);
    arredores.linhas.forEach((l) => linhaPorCodigo.set(l.codigo, l));
    atualizarFontes();
    mostrarEstado(estado, precisao);
    mostrarParadas();
    if (modo === "perto") voar({ center: coord, zoom: 15.5 });
  }

  function aoLocalizar(pos) {
    const coord = [pos.coords.longitude, pos.coords.latitude];
    if (metros(coord, SE) > RAIO_SP_METROS) {
      if (estadoAtual !== "fora") definirCentro(SE, "fora");
      return;
    }
    // Pequenos movimentos só mexem o ponto azul; andar mais de 300 m refaz as paradas.
    if (voce && metros(coord, voce.coord) < 300) {
      voce = { coord, precisao: pos.coords.accuracy };
      atualizarFontes();
      return;
    }
    definirCentro(coord, "usuario", pos.coords.accuracy);
  }

  function aoFalhar(erro) {
    if (voce) return; // já temos uma posição boa; mantém
    mostrarEstado(erro.code === 1 ? "negado" : "indisponivel");
  }

  let observador = null;
  function pedirLocalizacao() {
    if (!("geolocation" in navigator)) { mostrarEstado("sem-suporte"); return; }
    if (observador !== null) navigator.geolocation.clearWatch(observador);
    observador = navigator.geolocation.watchPosition(aoLocalizar, aoFalhar, {
      enableHighAccuracy: true,
      maximumAge: 30000,
      timeout: 20000,
    });
  }

  // ---------- Perto de você ----------

  const listaParadas = document.getElementById("paradas");

  function tempo(min) {
    return el("span", { class: "chegada__min", html: `${min}<small>min</small>` });
  }

  function mostrarParadas() {
    listaParadas.replaceChildren();
    arredores.paradas.slice(0, 4).forEach((p) => {
      const porLinha = new Map();
      p.chegadas.forEach((c) => {
        if (!porLinha.has(c.linha)) porLinha.set(c.linha, []);
        porLinha.get(c.linha).push(c);
      });

      const linhas = [...porLinha.values()].map((cs) => {
        const [primeira, segunda] = cs;
        const juntos = cs.some((c) => c.junto);
        const depois = juntos ? cs[2] : segunda;
        const filhos = [
          chipLinha(primeira.linha),
          el("span", { class: "chegada__destino" }, primeira.destino),
          el("span", { class: "chegada__tempo" },
            tempo(primeira.nossa),
            el("span", { class: "chegada__oficial" }, `SPTrans: ${primeira.oficial} min`)),
        ];
        if (juntos && depois) {
          filhos.push(el("p", { class: "chegada__aviso" }, `Vêm 2 juntos, em ${primeira.nossa} e ${segunda.nossa} min. Depois deles, o próximo só em ${depois.nossa} min.`));
        } else if (depois) {
          filhos[1].append(el("span", { class: "chegada__oficial" }, `próximo em ${depois.nossa} min`));
        }
        return el("li", { class: "chegada" }, filhos);
      });

      const aPe = Math.max(1, Math.round(p.distancia / 80));
      listaParadas.append(el("li", { class: "parada" },
        el("button", {
          type: "button",
          class: "parada__cabeca",
          "aria-label": `Parada ${p.codigo}, a ${p.distancia} metros. Mostrar no mapa.`,
          onclick: () => voar({ center: p.coord, zoom: 17 }),
        },
          el("span", { class: "parada__nome" }, `Parada ${p.codigo}`),
          el("span", { class: "parada__distancia" }, `${p.distancia} m, ${aPe} min a pé`)),
        el("ul", { class: "chegadas" }, linhas)));
    });
  }

  // ---------- A cidade ----------

  const dica = document.getElementById("dica");
  function mostrarDica(texto, x, y) {
    dica.textContent = texto;
    dica.hidden = false;
    dica.style.left = Math.min(x + 12, window.innerWidth - dica.offsetWidth - 8) + "px";
    dica.style.top = y + 16 + "px";
  }
  const esconderDica = () => { dica.hidden = true; };

  const NS = "http://www.w3.org/2000/svg";
  function svg(tag, attrs) {
    const e = document.createElementNS(NS, tag);
    Object.entries(attrs).forEach(([k, v]) => e.setAttribute(k, v));
    return e;
  }

  function tabela(cabecalho, linhas, numericas) {
    return el("table", {},
      el("thead", {}, el("tr", {}, cabecalho.map((c, i) => el("th", { class: numericas.includes(i) ? "num" : "" }, c)))),
      el("tbody", {}, linhas.map((cols) => el("tr", {}, cols.map((c, i) => el("td", { class: numericas.includes(i) ? "num" : "" }, String(c)))))));
  }

  function montarCidade() {
    const top = [...D.linhas].sort((a, b) => b.irregularidade - a.irregularidade).slice(0, 10);
    const maxEscala = Math.ceil(Math.max(...top.map((l) => l.maximo)) / 15) * 15;
    const pct = (m) => (m / maxEscala) * 100 + "%";

    const ranking = document.getElementById("ranking");
    const regua = svg("svg", { role: "presentation" });
    for (let m = 0; m <= maxEscala; m += 15) {
      const t = svg("text", { x: pct(m), y: 11, "text-anchor": m === 0 ? "start" : m === maxEscala ? "end" : "middle", class: "faixa__rotulo" });
      t.textContent = m === maxEscala ? `${m} min` : String(m);
      regua.append(t);
    }
    ranking.append(el("div", { class: "escala", "aria-hidden": "true" }, el("span", {}), regua));

    let selecionada = null;
    top.forEach((l) => {
      const texto = `Espera típica ${fmt(l.mediana)} min. Menor ${l.minimo}, maior ${l.maximo}. Promete a cada ${l.prometido} min.`;
      const f = svg("svg", { class: "faixa", "aria-hidden": "true" });
      f.append(svg("line", { class: "faixa__trilho", x1: "0%", x2: "100%", y1: 10, y2: 10 }));
      f.append(svg("rect", { class: "faixa__corpo", x: pct(l.minimo), width: pct(l.maximo - l.minimo), y: 8, height: 4, rx: 2 }));
      f.append(svg("line", { class: "faixa__prometido", x1: pct(l.prometido), x2: pct(l.prometido), y1: 2, y2: 18 }));
      f.append(svg("line", { x1: pct(l.mediana), x2: pct(l.mediana), y1: 3, y2: 17, stroke: "#ffffff", "stroke-width": 7, "stroke-linecap": "round" }));
      f.append(svg("line", { x1: pct(l.mediana), x2: pct(l.mediana), y1: 4, y2: 16, stroke: TINTA, "stroke-width": 3, "stroke-linecap": "round" }));

      const botao = el("button", {
        type: "button",
        class: "ranking-item",
        "aria-pressed": "false",
        "aria-label": `Linha ${l.codigo} para ${l.destino}. ${texto} Mostrar no mapa.`,
        onclick: () => {
          const mesma = selecionada === l.codigo;
          selecionada = mesma ? null : l.codigo;
          ranking.querySelectorAll(".ranking-item").forEach((b) => b.setAttribute("aria-pressed", "false"));
          if (!mesma) botao.setAttribute("aria-pressed", "true");
          destacarLinha(selecionada);
        },
        onmousemove: (e) => mostrarDica(texto, e.clientX, e.clientY),
        onmouseleave: esconderDica,
        onblur: esconderDica,
      },
        chipLinha(l.codigo),
        el("span", { class: "ranking-item__dados" },
          el("span", { class: "ranking-item__frase", html: `Promete <b>${l.prometido} min</b>, hoje de ${l.minimo} a ${l.maximo}` }),
          f));
      ranking.append(botao);
    });
    document.getElementById("tabela-linhas").append(tabela(
      ["Linha", "Destino", "Promete (min)", "Menor", "Típica", "Maior"],
      top.map((l) => [l.codigo, l.destino, l.prometido, l.minimo, fmt(l.mediana), l.maximo]),
      [2, 3, 4, 5]));

    const comboios = document.getElementById("comboios");
    D.comboios.forEach((c) => {
      comboios.append(el("li", {},
        el("button", {
          type: "button",
          class: "comboio",
          onclick: () => {
            const o = D.onibus.find((x) => x.prefixo === c.prefixos[0]);
            destacarLinha(null);
            voar({ center: posicao(o), zoom: 15 });
          },
        },
          chipLinha(c.linha),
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
  function trocarModo(novo) {
    modo = novo;
    botaoPerto.setAttribute("aria-pressed", String(novo === "perto"));
    botaoCidade.setAttribute("aria-pressed", String(novo === "cidade"));
    document.getElementById("vista-perto").hidden = novo !== "perto";
    document.getElementById("vista-cidade").hidden = novo !== "cidade";
    folha.scrollTop = 0;
    esconderDica();
    destacarLinha(null);
    if (novo === "perto") voar({ center: centro, zoom: 15.5 });
    else voar({ center: [-46.63, -23.57], zoom: 10.2 });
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
