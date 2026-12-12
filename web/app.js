// Observatório do Ônibus SP: mapa, ranking, comboios, regiões e "meu ponto".
// Por enquanto lê window.DADOS_SIMULADOS; depois vai ler a nossa API.
(function () {
  "use strict";

  const D = window.DADOS_SIMULADOS;
  const menosMovimento = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  const linhaPorCodigo = new Map(D.linhas.map((l) => [l.codigo, l]));
  const regiaoPorId = new Map(D.REGIOES.map((r) => [r.id, r]));
  const fmt = (n) => n.toLocaleString("pt-BR", { maximumFractionDigits: 1 });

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

  function led(codigo, destino) {
    return el("span", { class: "led" },
      el("span", { class: "led__codigo" }, codigo),
      el("span", { class: "led__destino" }, destino));
  }

  // ---------- Letreiro do topo ----------

  const ranking = [...D.linhas].sort((a, b) => b.irregularidade - a.irregularidade);
  const pior = ranking[0];
  const fatos = [
    `${fmt(D.onibus.length)} ônibus no mapa agora`,
    `${D.comboios.length} comboios rodando agora`,
    `Pior linha hoje: ${pior.codigo} ${pior.destino}`,
    `Espera de até ${pior.maximo} min na ${pior.codigo}`,
  ];
  const fato = document.getElementById("fato");
  let fatoAtual = 0;
  fato.textContent = fatos[0];
  if (!menosMovimento) {
    setInterval(() => {
      fato.classList.add("trocando");
      setTimeout(() => {
        fatoAtual = (fatoAtual + 1) % fatos.length;
        fato.textContent = fatos[fatoAtual];
        fato.classList.remove("trocando");
      }, 400);
    }, 6000);
  }

  // ---------- Mapa ----------

  const mapa = new maplibregl.Map({
    container: "mapa",
    style: "https://tiles.openfreemap.org/styles/positron",
    center: [-46.62, -23.56],
    zoom: 10.2,
    attributionControl: { compact: true },
  });
  mapa.addControl(new maplibregl.NavigationControl({ showCompass: false }), "top-right");

  function posicao(o) {
    const pts = linhaPorCodigo.get(o.linha).pontos;
    const x = o.t * (pts.length - 1);
    const i = Math.min(Math.floor(x), pts.length - 2);
    const f = x - i;
    return [pts[i][0] + (pts[i + 1][0] - pts[i][0]) * f, pts[i][1] + (pts[i + 1][1] - pts[i][1]) * f];
  }

  function geojsonOnibus() {
    return {
      type: "FeatureCollection",
      features: D.onibus.map((o) => ({
        type: "Feature",
        properties: { prefixo: o.prefixo, linha: o.linha, comboio: !!o.comboio },
        geometry: { type: "Point", coordinates: posicao(o) },
      })),
    };
  }

  function andar() {
    D.onibus.forEach((o) => {
      o.t += o.velocidade * o.sentido * (menosMovimento ? 30 : 1);
      if (o.t > 1) { o.t = 2 - o.t; o.sentido = -1; }
      if (o.t < 0) { o.t = -o.t; o.sentido = 1; }
    });
    const fonte = mapa.getSource("onibus");
    if (fonte) fonte.setData(geojsonOnibus());
  }

  mapa.on("load", () => {
    mapa.addSource("trajetos", {
      type: "geojson",
      data: {
        type: "FeatureCollection",
        features: D.linhas.map((l) => ({
          type: "Feature",
          properties: { codigo: l.codigo },
          geometry: { type: "LineString", coordinates: l.pontos },
        })),
      },
    });
    mapa.addSource("onibus", { type: "geojson", data: geojsonOnibus() });

    mapa.addLayer({
      id: "trajetos",
      type: "line",
      source: "trajetos",
      paint: { "line-color": "#7d878e", "line-width": 1, "line-opacity": 0.35 },
    });
    mapa.addLayer({
      id: "trajeto-destaque",
      type: "line",
      source: "trajetos",
      filter: ["==", ["get", "codigo"], ""],
      paint: { "line-color": "#1e252b", "line-width": 3 },
    });
    mapa.addLayer({
      id: "onibus",
      type: "circle",
      source: "onibus",
      filter: ["!", ["get", "comboio"]],
      paint: {
        "circle-radius": ["interpolate", ["linear"], ["zoom"], 9, 2.5, 14, 6],
        "circle-color": "#1e252b",
        "circle-stroke-color": "#ffffff",
        "circle-stroke-width": 1,
      },
    });
    mapa.addLayer({
      id: "comboio",
      type: "circle",
      source: "onibus",
      filter: ["get", "comboio"],
      paint: {
        "circle-radius": ["interpolate", ["linear"], ["zoom"], 9, 5, 14, 9],
        "circle-color": "#ffb21c",
        "circle-stroke-color": "#1e252b",
        "circle-stroke-width": 1.5,
      },
    });

    const popup = new maplibregl.Popup({ closeButton: false, closeOnClick: false, offset: 10 });
    ["onibus", "comboio"].forEach((camada) => {
      mapa.on("mouseenter", camada, (e) => {
        mapa.getCanvas().style.cursor = "pointer";
        const p = e.features[0].properties;
        const l = linhaPorCodigo.get(p.linha);
        const r = regiaoPorId.get(l.regiao);
        const comboio = p.comboio === true || p.comboio === "true";
        popup
          .setLngLat(e.features[0].geometry.coordinates)
          .setHTML(
            `<strong>${l.codigo}</strong> para ${l.destino}<br>` +
            `Ônibus ${p.prefixo}, região ${r.nome}` +
            (comboio ? "<br><strong>Andando em comboio</strong>" : ""))
          .addTo(mapa);
      });
      mapa.on("mouseleave", camada, () => {
        mapa.getCanvas().style.cursor = "";
        popup.remove();
      });
    });

    setInterval(andar, menosMovimento ? 30000 : 1000);
  });

  function destacarLinha(codigo) {
    if (!mapa.getLayer("trajeto-destaque")) return;
    mapa.setFilter("trajeto-destaque", ["==", ["get", "codigo"], codigo || ""]);
    if (!codigo) return;
    const pts = linhaPorCodigo.get(codigo).pontos;
    const limites = pts.reduce((b, p) => b.extend(p), new maplibregl.LngLatBounds(pts[0], pts[0]));
    mapa.fitBounds(limites, { padding: 60, duration: menosMovimento ? 0 : 900 });
  }

  // ---------- Dica (tooltip) ----------

  const dica = document.getElementById("dica");
  function mostrarDica(texto, x, y) {
    dica.textContent = texto;
    dica.hidden = false;
    const largura = dica.offsetWidth;
    dica.style.left = Math.min(x + 12, window.innerWidth - largura - 8) + "px";
    dica.style.top = y + 16 + "px";
  }
  function esconderDica() { dica.hidden = true; }

  // ---------- Ranking de linhas ----------

  const top = ranking.slice(0, 12);
  const maxEscala = Math.ceil(Math.max(...top.map((l) => l.maximo)) / 15) * 15;
  const pct = (min) => (min / maxEscala) * 100 + "%";
  const NS = "http://www.w3.org/2000/svg";

  function svg(tag, attrs) {
    const e = document.createElementNS(NS, tag);
    Object.entries(attrs).forEach(([k, v]) => e.setAttribute(k, v));
    return e;
  }

  const escala = document.getElementById("escala");
  const reguaSvg = svg("svg", { role: "presentation" });
  for (let m = 0; m <= maxEscala; m += 15) {
    const ancora = m === 0 ? "start" : m === maxEscala ? "end" : "middle";
    const t = svg("text", { x: pct(m), y: 14, "text-anchor": ancora, class: "faixa__rotulo" });
    t.textContent = m === maxEscala ? `${m} min` : String(m);
    reguaSvg.append(t);
  }
  escala.append(el("span", {}, "minutos de espera"), reguaSvg);

  const legendaFaixa = document.createElement("p");
  legendaFaixa.className = "legenda-faixa";
  legendaFaixa.innerHTML =
    '<span><svg width="14" height="14" aria-hidden="true"><line x1="7" x2="7" y1="1" y2="13" stroke="#1e252b" stroke-width="3" stroke-linecap="round"/></svg> espera típica</span>' +
    '<span><svg width="14" height="14" aria-hidden="true"><line x1="7" x2="7" y1="0" y2="14" stroke="#1e252b" stroke-width="1.5" stroke-dasharray="2 2"/></svg> prometido</span>' +
    '<span><svg width="22" height="14" aria-hidden="true"><rect x="0" y="5" width="22" height="4" rx="2" fill="#4f5a63"/></svg> da menor à maior espera</span>';
  escala.before(legendaFaixa);

  function faixa(l) {
    const s = svg("svg", { class: "faixa", "aria-hidden": "true" });
    s.append(svg("line", { class: "faixa__trilho", x1: "0%", x2: "100%", y1: 12, y2: 12 }));
    s.append(svg("rect", { class: "faixa__corpo", x: pct(l.minimo), width: pct(l.maximo - l.minimo), y: 10, height: 4, rx: 2 }));
    s.append(svg("line", { class: "faixa__prometido", x1: pct(l.prometido), x2: pct(l.prometido), y1: 3, y2: 21 }));
    s.append(svg("line", { x1: pct(l.mediana), x2: pct(l.mediana), y1: 5, y2: 19, stroke: "#e3e5e1", "stroke-width": 7, "stroke-linecap": "round" }));
    s.append(svg("line", { x1: pct(l.mediana), x2: pct(l.mediana), y1: 6, y2: 18, stroke: "#1e252b", "stroke-width": 3, "stroke-linecap": "round" }));
    return s;
  }

  let linhaSelecionada = null;
  const listaRanking = document.getElementById("ranking");
  top.forEach((l, i) => {
    const textoDica = `Espera típica ${fmt(l.mediana)} min. Menor ${l.minimo} min, maior ${l.maximo} min. Promete a cada ${l.prometido} min.`;
    const botao = el("button", {
      class: "linha-btn",
      type: "button",
      "aria-pressed": "false",
      "aria-label": `Linha ${l.codigo} para ${l.destino}. ${textoDica} Mostrar no mapa.`,
      onclick: () => {
        const mesma = linhaSelecionada === l.codigo;
        linhaSelecionada = mesma ? null : l.codigo;
        listaRanking.querySelectorAll(".linha-btn").forEach((b) => b.setAttribute("aria-pressed", "false"));
        if (!mesma) botao.setAttribute("aria-pressed", "true");
        destacarLinha(linhaSelecionada);
      },
      onmousemove: (e) => mostrarDica(textoDica, e.clientX, e.clientY),
      onmouseleave: esconderDica,
      onfocus: () => { const r = botao.getBoundingClientRect(); mostrarDica(textoDica, r.left + 160, r.bottom - 8); },
      onblur: esconderDica,
    },
      led(l.codigo, l.destino),
      el("span", { class: "linha-btn__dados" },
        el("p", { class: "linha-btn__frase", html: `Promete <strong>${l.prometido} min</strong>, hoje de ${l.minimo} a ${l.maximo}` }),
        faixa(l)));
    listaRanking.append(el("li", { class: "ranking__item" }, botao));
  });

  function tabela(cabecalho, linhas, numericas) {
    return el("table", {},
      el("thead", {}, el("tr", {}, cabecalho.map((c, i) => el("th", { class: numericas.includes(i) ? "num" : "" }, c)))),
      el("tbody", {}, linhas.map((cols) => el("tr", {}, cols.map((c, i) => el("td", { class: numericas.includes(i) ? "num" : "" }, String(c)))))));
  }

  document.getElementById("tabela-linhas").append(tabela(
    ["Linha", "Destino", "Promete (min)", "Menor", "Típica", "Maior"],
    top.map((l) => [l.codigo, l.destino, l.prometido, l.minimo, fmt(l.mediana), l.maximo]),
    [2, 3, 4, 5]));

  // ---------- Comboios ----------

  const listaComboios = document.getElementById("comboios");
  D.comboios.forEach((c) => {
    const l = linhaPorCodigo.get(c.linha);
    listaComboios.append(el("li", {},
      el("button", {
        class: "comboio-btn",
        type: "button",
        onclick: () => {
          const o = D.onibus.find((x) => x.prefixo === c.prefixos[0]);
          destacarLinha(null);
          mapa.flyTo({ center: posicao(o), zoom: 14.5, duration: menosMovimento ? 0 : 1200 });
        },
      },
        led(l.codigo, l.destino),
        el("span", {},
          el("p", { class: "comboio-btn__frase" }, `${c.quantidade} ônibus a ${c.distanciaMetros} m um do outro`),
          el("p", { class: "comboio-btn__onde" }, `${c.rua}, juntos há ${c.minutosJuntos} min`)))));
  });

  // ---------- Regiões ----------

  const regioesOrdenadas = [...D.regioes].sort((a, b) => b.excessoMedio - a.excessoMedio);
  const maxExcesso = Math.max(...regioesOrdenadas.map((r) => r.excessoMedio)) || 1;
  const listaRegioes = document.getElementById("regioes");
  regioesOrdenadas.forEach((r) => {
    listaRegioes.append(el("li", { class: "regiao" },
      el("span", { class: "regiao__nome" }, el("i", { class: "regiao__cor", style: `background:${r.cor}` }), r.nome),
      el("span", { class: "regiao__barra" },
        el("span", { class: "regiao__preenchimento", style: `display:block;width:${(r.excessoMedio / maxExcesso) * 100}%;background:${r.cor}` })),
      el("span", { class: "regiao__valor" }, `+${fmt(r.excessoMedio)} min`),
      el("p", { class: "regiao__pior" }, `Pior linha: ${r.pior}`)));
  });
  document.getElementById("tabela-regioes").append(tabela(
    ["Região", "Linhas", "Maior espera além do prometido (min)", "Pior linha"],
    regioesOrdenadas.map((r) => [r.nome, r.linhas, fmt(r.excessoMedio), r.pior]),
    [1, 2]));

  // ---------- Meu ponto ----------

  const lista = document.getElementById("lista-pontos");
  D.pontos.forEach((p) => lista.append(el("option", { value: p.nome })));

  const chegadas = document.getElementById("chegadas");
  function mostrarPonto(texto) {
    chegadas.replaceChildren();
    const busca = texto.trim().toLowerCase();
    const ponto = busca && D.pontos.find((p) => p.nome.toLowerCase().includes(busca));
    if (!ponto) {
      chegadas.append(el("p", { class: "vazio" },
        busca
          ? `Nenhum ponto encontrado com "${texto.trim()}". Tente o nome da avenida ou do terminal.`
          : `Escolha um ponto para ver os próximos ônibus. Por exemplo: ${D.pontos[0].nome}.`));
      return;
    }
    const primeiro = ponto.chegadas[0];
    chegadas.append(
      el("p", { class: "chegadas__nome" }, ponto.nome),
      el("ul", { class: "chegadas__quadro" },
        ponto.chegadas.map((c) => el("li", { class: "chegada" },
          el("span", { class: "chegada__linha" }, c.linha),
          el("span", { class: "chegada__destino" }, c.destino),
          el("span", { class: "chegada__min" }, `${c.nossa} min`)))),
      el("p", { class: "chegadas__nota" },
        `Previsão do Observatório. Para a ${primeiro.linha}, a SPTrans diz ${primeiro.oficial} min.`));
  }
  document.getElementById("busca-ponto").addEventListener("input", (e) => mostrarPonto(e.target.value));
  mostrarPonto("");

  // ---------- Abas ----------

  const abas = [...document.querySelectorAll(".aba")];
  function ativar(aba, focar) {
    abas.forEach((a) => {
      const ativa = a === aba;
      a.setAttribute("aria-selected", String(ativa));
      a.tabIndex = ativa ? 0 : -1;
      document.getElementById(a.getAttribute("aria-controls")).hidden = !ativa;
    });
    if (focar) aba.focus();
    esconderDica();
  }
  abas.forEach((a, i) => {
    a.addEventListener("click", () => ativar(a));
    a.addEventListener("keydown", (e) => {
      if (e.key === "ArrowRight") ativar(abas[(i + 1) % abas.length], true);
      if (e.key === "ArrowLeft") ativar(abas[(i - 1 + abas.length) % abas.length], true);
    });
  });
})();
