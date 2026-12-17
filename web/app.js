// Observatório do Ônibus SP
// Tudo o que aparece vem da SPTrans, pela nossa API: posição dos ônibus,
// paradas, previsão de chegada e ônibus andando grudados. Nada é inventado:
// sem dado, a tela diz que não tem.
// Parte sempre da localização do usuário. Sem permissão, fora de SP ou sem
// suporte, mostra a região da Sé e diz o motivo na tela.
(function () {
  "use strict";

  const SE = [-46.6339, -23.5503];
  const CENTRO_CIDADE = [-46.63, -23.57];
  const RAIO_SP_METROS = 45000;
  const RAIO_PARADAS = 600;   // metros: paradas listadas em "Perto de você"
  const RAIO_PERTO = 1000;    // metros: ônibus contados como "perto"
  const MAX_PARADAS = 5;
  const ZOOM_PARADAS = 15;    // daqui para perto, o mapa mostra todas as paradas da tela
  const TINTA = "#172026";
  const AMBAR = "#e8890c";    // anel dos ônibus andando grudados
  const CINZA_PARADO = "#8d969e"; // ônibus parado no mesmo lugar há 10 min ou mais
  const menosMovimento = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  const celular = () => window.matchMedia("(max-width: 760px)").matches;

  const estado = {
    centro: SE,
    voce: null,           // { coord, precisao } quando a posição é do usuário
    local: null,          // usuario | aguardando | negado | indisponivel | fora | sem-suporte | inseguro
    modo: "perto",        // perto | cidade | linha
    modoAntesDaLinha: "perto",
    linha: null,          // { id, letreiro, destino } da linha aberta
    paradas: [],          // paradas reais perto do centro, com distância
    paradaAvulsa: null,   // parada tocada no mapa ou na tela da linha, fora da lista de perto
    paradasMapa: [],      // todas as paradas da área da tela (só com o mapa de perto)
    trajeto: null,        // { desenho, paradas } da linha aberta
    situacaoParadas: "carregando", // carregando | ok | erro
    fonteParadas: null,   // gtfs (todas) | sptrans (só as que ela informa)
    previsoes: new Map(), // código da parada -> { linhas, recebidoEm } ou { erro: true }
    parada: null,         // código da parada selecionada
  };

  const frota = {
    online: null,         // null = ainda não sabemos; false = API fora
    veiculos: new Map(),  // prefixo -> { linha, idLinha, destino, horario, acessivel, de, para }
    coletadoEm: null,
    totalCidade: 0,
    paradosCidade: 0,     // dos da cidade, quantos estão parados no mesmo lugar há 10+ min
    referenciaGPS: 0,     // "agora" da frota pelo relógio da SPTrans, na coleta
    velha: false,         // a última coleta é velha demais para mostrar
    inicioAnimacao: 0,
    daLinha: null,        // id da linha quando os veículos são só dela (tela da linha)
    daRota: false,        // os veículos são só os da rota escolhida (aba "Para onde vamos")
  };

  const grudados = {
    pronto: false,        // false = o servidor ainda não tem histórico para saber
    lista: [],
    prefixos: new Set(),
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
    filhos.flat().forEach((f) => f !== null && f !== undefined && f !== false && e.append(f));
    return e;
  }

  function metros(a, b) {
    const rad = Math.PI / 180;
    const dLat = (b[1] - a[1]) * rad;
    const dLon = (b[0] - a[0]) * rad;
    const h = Math.sin(dLat / 2) ** 2 + Math.cos(a[1] * rad) * Math.cos(b[1] * rad) * Math.sin(dLon / 2) ** 2;
    return 6371000 * 2 * Math.asin(Math.sqrt(h));
  }

  // Caixa (oeste, sul, leste, norte) com "raio" metros em volta de um ponto.
  function caixaEmVolta(coord, raio) {
    const dLat = raio / 111320;
    const dLon = raio / (111320 * Math.cos((coord[1] * Math.PI) / 180));
    return [coord[0] - dLon, coord[1] - dLat, coord[0] + dLon, coord[1] + dLat];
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

  // Sempre na hora de São Paulo, mesmo com o celular em outro fuso.
  const hora = (d) => d.toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit", timeZone: "America/Sao_Paulo" });
  const horaSeg = (d) => d.toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit", second: "2-digit", timeZone: "America/Sao_Paulo" });
  const numero = (n) => n.toLocaleString("pt-BR");
  const plural = (n, um, varios) => `${numero(n)} ${n === 1 ? um : varios}`;

  // "TERM. PQ. D. PEDRO II" -> "Term. Pq. D. Pedro II". Siglas com barra
  // ("B/C") e numerais romanos ficam como estão.
  const MINUSCULAS = new Set(["de", "da", "do", "das", "dos", "e"]);
  function nomeProprio(texto) {
    return (texto || "").trim().toLowerCase().split(/\s+/).map((p, i) => {
      if (/^(i|ii|iii|iv|v|vi)$/.test(p) || (p.includes("/") && p.length <= 3)) return p.toUpperCase();
      if (i > 0 && MINUSCULAS.has(p)) return p;
      return p.charAt(0).toUpperCase() + p.slice(1);
    }).join(" ");
  }

  // Número da linha como no letreiro do ônibus. Clicável abre a tela da linha.
  function chipLinha(l, clicavel) {
    if (!clicavel) return el("span", { class: "linha" }, l.letreiro);
    return el("button", {
      type: "button",
      class: "linha linha--botao",
      "aria-label": `Ver a linha ${l.letreiro} para ${nomeProprio(l.destino)}`,
      onclick: (e) => { e.stopPropagation(); abrirLinha(l); },
    }, l.letreiro);
  }

  // ---------- Relógio do servidor ----------
  // A hora do celular pode estar errada. A idade da coleta e de cada posição
  // é medida pelo relógio do servidor, que vem no cabeçalho Date de toda
  // resposta (precisão de 1 s, que basta aqui).
  let diferencaRelogio = 0; // ms: servidor menos este aparelho
  const agoraServidor = () => Date.now() + diferencaRelogio;
  function acertarRelogio(resp) {
    const d = Date.parse(resp.headers.get("Date") || "");
    if (!Number.isNaN(d)) diferencaRelogio = d + 500 - Date.now();
  }

  async function pedirJSON(url) {
    const resp = await fetch(url, { cache: "no-store" });
    acertarRelogio(resp);
    if (!resp.ok) throw new Error(`${url}: status ${resp.status}`);
    return resp.json();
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
        else voar({ center: estado.voce.coord, zoom: 16 });
      } else {
        pedirLocalizacao();
      }
    },
  });
  mapa.addControl({
    onAdd: () => el("div", { class: "maplibregl-ctrl maplibregl-ctrl-group" }, botaoLocal),
    onRemove: () => {},
  }, "top-right");

  const colecao = (features) => ({ type: "FeatureCollection", features });
  const ponto = (coord, properties) => ({ type: "Feature", properties, geometry: { type: "Point", coordinates: coord } });

  // Paradas da lista de "Perto de você", com a escolhida no mapa na frente.
  function paradasListadas() {
    const a = estado.paradaAvulsa;
    return a ? [a, ...estado.paradas.filter((p) => p.codigo !== a.codigo)] : estado.paradas;
  }

  function paradasNoMapa() {
    if (estado.modo === "linha") return estado.trajeto ? estado.trajeto.paradas : [];
    const todas = new Map(paradasListadas().map((p) => [p.codigo, p]));
    if (mapa.getZoom() >= ZOOM_PARADAS) estado.paradasMapa.forEach((p) => { if (!todas.has(p.codigo)) todas.set(p.codigo, p); });
    return [...todas.values()];
  }
  const geoParadas = () => colecao(paradasNoMapa().map((p) => ponto([p.lon, p.lat], { codigo: p.codigo })));
  const geoTrajeto = () => colecao(estado.modo === "linha" && estado.trajeto
    ? [{ type: "Feature", properties: {}, geometry: { type: "LineString", coordinates: estado.trajeto.desenho } }]
    : []);
  const geoVoce = () => !estado.voce ? colecao([]) : colecao([
    { type: "Feature", properties: { tipo: "precisao" }, geometry: { type: "Polygon", coordinates: [circulo(estado.voce.coord, Math.min(estado.voce.precisao, 500))] } },
    ponto(estado.voce.coord, { tipo: "ponto" }),
  ]);

  function atualizarFonte(nome, dados) {
    const fonte = mapa.getSource(nome);
    if (fonte) fonte.setData(dados);
  }

  function marcarParadaNoMapa(codigo) {
    if (mapa.getLayer("parada-selecionada")) mapa.setFilter("parada-selecionada", ["==", ["get", "codigo"], codigo || 0]);
  }

  const voar = (opcoes) => mapa.flyTo({ ...opcoes, duration: menosMovimento ? 0 : 1100 });

  // Coleta nova chega a cada ~10 s. Sem coleta nova há COLETA_ATRASADA_MS a
  // tela avisa; há COLETA_VELHA_MS os ônibus saem do mapa. Cada ônibus sai
  // do mapa quando a posição dele passa de GPS_VELHO_S (a mesma regra do
  // servidor). Posição velha seria mostrar o ônibus onde ele não está.
  const COLETA_ATRASADA_MS = 45000;
  const COLETA_VELHA_MS = 90000;
  const GPS_VELHO_S = 180;

  // Quanto mais velha a posição, mais apagado o ônibus (normal: até ~45 s).
  const OPACIDADE_ONIBUS = ["interpolate", ["linear"], ["get", "idade"], 60, 1, GPS_VELHO_S, 0.35];

  // Na aba "Para onde vamos" o mapa mostra só a rota e os ônibus das linhas
  // dela: os pontos de parada saem, para não poluir.
  function paradasNoModo() {
    if (!mapa.getLayer("paradas")) return;
    const vis = estado.modo === "ir" ? "none" : "visible";
    mapa.setLayoutProperty("paradas", "visibility", vis);
    mapa.setLayoutProperty("parada-selecionada", "visibility", vis);
    atualizarFonte("paradas", geoParadas());
  }

  // Todas as paradas da área da tela, com o mapa de perto. Sem o GTFS no
  // servidor não pede: cada área nova custaria dezenas de chamadas à SPTrans.
  let pedidoParadasMapa = 0;
  async function buscarParadasMapa() {
    const meu = ++pedidoParadasMapa;
    if (estado.fonteParadas === "gtfs" && mapa.getZoom() >= ZOOM_PARADAS && (estado.modo === "perto" || estado.modo === "cidade")) {
      const b = mapa.getBounds();
      const area = [b.getWest(), b.getSouth(), b.getEast(), b.getNorth()].map((n) => n.toFixed(5)).join(",");
      try {
        const dados = await pedirJSON(`/api/paradas?bbox=${area}`);
        if (meu !== pedidoParadasMapa) return;
        estado.paradasMapa = dados.paradas;
      } catch (e) { /* ficam as que já estavam; o próximo movimento tenta de novo */ }
    }
    atualizarFonte("paradas", geoParadas());
  }

  // "style.load" chega assim que o estilo do mapa é lido, antes dos quadros
  // de rua. Esperar o "load" (mapa todo desenhado) atrasava os ônibus em
  // ~1,5 s na abertura.
  mapa.once("style.load", () => {
    mapa.addSource("onibus", { type: "geojson", data: colecao([]) });
    mapa.addSource("paradas", { type: "geojson", data: geoParadas() });
    mapa.addSource("voce", { type: "geojson", data: geoVoce() });

    mapa.addLayer({
      id: "voce-precisao", type: "fill", source: "voce",
      filter: ["==", ["get", "tipo"], "precisao"],
      paint: { "fill-color": "#2563eb", "fill-opacity": 0.12 },
    });
    mapa.addSource("rota", { type: "geojson", data: colecao([]) });
    mapa.addLayer({
      id: "rota-a-pe", type: "line", source: "rota",
      filter: ["==", ["get", "modo"], "a_pe"],
      layout: { "line-cap": "round", "line-join": "round" },
      paint: { "line-color": "#56626b", "line-width": 3.5, "line-dasharray": [0.1, 2] },
    });
    mapa.addLayer({
      id: "rota-borda", type: "line", source: "rota",
      filter: ["all", ["==", ["geometry-type"], "LineString"], ["!=", ["get", "modo"], "a_pe"]],
      layout: { "line-cap": "round", "line-join": "round" },
      paint: { "line-color": "#ffffff", "line-width": 9 },
    });
    mapa.addLayer({
      id: "rota-conducao", type: "line", source: "rota",
      filter: ["all", ["==", ["geometry-type"], "LineString"], ["!=", ["get", "modo"], "a_pe"]],
      layout: { "line-cap": "round", "line-join": "round" },
      paint: { "line-color": ["get", "cor"], "line-width": 5 },
    });
    mapa.addLayer({
      id: "rota-destino", type: "circle", source: "rota",
      filter: ["==", ["geometry-type"], "Point"],
      paint: { "circle-radius": 8, "circle-color": "#ffffff", "circle-stroke-color": TINTA, "circle-stroke-width": 4 },
    });
    // Caminho oficial da linha aberta.
    mapa.addSource("trajeto", { type: "geojson", data: geoTrajeto() });
    mapa.addLayer({
      id: "trajeto-borda", type: "line", source: "trajeto",
      layout: { "line-cap": "round", "line-join": "round" },
      paint: { "line-color": "#ffffff", "line-width": 8 },
    });
    mapa.addLayer({
      id: "trajeto", type: "line", source: "trajeto",
      layout: { "line-cap": "round", "line-join": "round" },
      paint: { "line-color": "#56626b", "line-width": 4 },
    });
    mapa.addLayer({
      id: "paradas", type: "circle", source: "paradas",
      paint: {
        "circle-radius": ["interpolate", ["linear"], ["zoom"], 12, 2.5, 16, 6],
        "circle-color": "#ffffff",
        "circle-stroke-color": TINTA,
        "circle-stroke-width": 2,
      },
    });
    mapa.addLayer({
      id: "parada-selecionada", type: "circle", source: "paradas",
      filter: ["==", ["get", "codigo"], 0],
      paint: {
        "circle-radius": ["interpolate", ["linear"], ["zoom"], 12, 5, 16, 10],
        "circle-color": "#ffffff",
        "circle-stroke-color": "#2563eb",
        "circle-stroke-width": 4,
      },
    });
    mapa.addLayer({
      id: "onibus", type: "circle", source: "onibus",
      paint: {
        "circle-radius": ["interpolate", ["linear"], ["zoom"], 9, ["case", ["get", "grudado"], 3.5, 2], 15, ["case", ["get", "grudado"], 8, 6.5]],
        // Parado (ponto final, recolhido): está ali de verdade, mas não rodando.
        "circle-color": ["case", ["get", "parado"], CINZA_PARADO, TINTA],
        "circle-stroke-color": ["case", ["get", "grudado"], AMBAR, "#ffffff"],
        "circle-stroke-width": ["interpolate", ["linear"], ["zoom"], 9, ["case", ["get", "grudado"], 1.5, 0.5], 15, ["case", ["get", "grudado"], 3.5, 1.5]],
        // Posição velha (o ônibus parou de mandar GPS) fica mais apagada.
        "circle-opacity": OPACIDADE_ONIBUS,
      },
    });
    mapa.addLayer({
      id: "voce", type: "circle", source: "voce",
      filter: ["==", ["get", "tipo"], "ponto"],
      paint: { "circle-radius": 7, "circle-color": "#2563eb", "circle-stroke-color": "#ffffff", "circle-stroke-width": 3 },
    });
    paradasNoModo();

    const popup = new maplibregl.Popup({ closeButton: false, closeOnClick: false, offset: 10 });
    mapa.on("mouseenter", "onibus", (e) => {
      mapa.getCanvas().style.cursor = "pointer";
      const prefixo = e.features[0].properties.prefixo;
      const v = frota.veiculos.get(prefixo);
      if (!v) return;
      popup.setLngLat(e.features[0].geometry.coordinates)
        .setHTML(`<strong>${v.linha}</strong> para ${nomeProprio(v.destino)}<br>Ônibus ${prefixo}, posição das ${hora(new Date(v.horario * 1000))}` +
          (v.acessivel ? "<br>Acessível" : "") +
          (v.paradoDesde ? `<br><strong>Parado no mesmo lugar há pelo menos ${Math.floor((v.horario - v.paradoDesde) / 60)} min</strong>` : "") +
          (grudados.prefixos.has(prefixo) ? "<br><strong>Andando grudado em outro da mesma linha</strong>" : ""))
        .addTo(mapa);
    });
    mapa.on("mouseleave", "onibus", () => { mapa.getCanvas().style.cursor = ""; popup.remove(); });
    mapa.on("click", "onibus", (e) => {
      popup.remove();
      const v = frota.veiculos.get(e.features[0].properties.prefixo);
      if (v) abrirLinha({ id: v.idLinha, letreiro: v.linha, destino: v.destino });
    });

    mapa.on("mouseenter", "paradas", () => { mapa.getCanvas().style.cursor = "pointer"; });
    mapa.on("mouseleave", "paradas", () => { mapa.getCanvas().style.cursor = ""; });
    mapa.on("click", "paradas", (e) => {
      // Ônibus em cima da parada: o toque é no ônibus.
      if (mapa.queryRenderedFeatures(e.point, { layers: ["onibus"] }).length) return;
      const codigo = e.features[0].properties.codigo;
      abrirParada(paradasNoMapa().find((p) => p.codigo === codigo), false);
    });

    buscarFrota();
    buscarGrudados();
  });

  // ---------- Ônibus (posição real, da nossa API) ----------

  const ANIMACAO_MS = 1500;

  // Área pedida à API: a tela com folga e, em "Perto de você", sempre o
  // raio de 1 km em volta do centro (no celular a tela é menor que isso).
  function areaDosOnibus() {
    if (mapa.getZoom() < 11) return null; // de longe, a frota inteira
    const b = mapa.getBounds();
    const mx = (b.getEast() - b.getWest()) * 0.3;
    const my = (b.getNorth() - b.getSouth()) * 0.3;
    let caixa = [b.getWest() - mx, b.getSouth() - my, b.getEast() + mx, b.getNorth() + my];
    if (estado.modo === "perto") {
      const c = caixaEmVolta(estado.centro, RAIO_PERTO * 1.1);
      caixa = [Math.min(caixa[0], c[0]), Math.min(caixa[1], c[1]), Math.max(caixa[2], c[2]), Math.max(caixa[3], c[3])];
    }
    return caixa.map((n) => n.toFixed(5)).join(",");
  }

  function posicaoAnimada(v, agora) {
    if (menosMovimento) return v.para;
    const f = Math.min(1, (agora - frota.inicioAnimacao) / ANIMACAO_MS);
    const s = f * f * (3 - 2 * f); // suaviza começo e fim
    return [v.de[0] + (v.para[0] - v.de[0]) * s, v.de[1] + (v.para[1] - v.de[1]) * s];
  }

  // Segundos desde a posição do ônibus. Duas diferenças, cada uma num relógio
  // só: a da SPTrans (referência da frota menos o GPS do ônibus, na coleta) e
  // a do servidor (agora menos a hora da coleta). O relógio do celular não entra.
  function idadeDaPosicao(v) {
    const desdeColeta = (agoraServidor() - frota.coletadoEm.getTime()) / 1000;
    if (!frota.referenciaGPS) return agoraServidor() / 1000 - v.horario;
    return frota.referenciaGPS - v.horario + desdeColeta;
  }

  function desenharFrota() {
    const agora = performance.now();
    const feats = [];
    frota.veiculos.forEach((v, prefixo) => {
      feats.push(ponto(posicaoAnimada(v, agora), {
        prefixo,
        idade: Math.round(idadeDaPosicao(v)),
        grudado: grudados.prefixos.has(prefixo),
        parado: Boolean(v.paradoDesde),
      }));
    });
    atualizarFonte("onibus", colecao(feats));
    if (!menosMovimento && agora - frota.inicioAnimacao < ANIMACAO_MS) requestAnimationFrame(desenharFrota);
  }

  let pedidoFrota = 0;
  async function buscarFrota() {
    if (!mapa.getSource("onibus")) return;
    const meu = ++pedidoFrota;
    const daLinha = estado.modo === "linha" ? estado.linha.id : null;
    const daRota = estado.modo === "ir";
    let url;
    if (daLinha) {
      url = `/api/posicoes?linha=${estado.linha.id}`;
    } else if (daRota) {
      // Só os ônibus das linhas da rota, no sentido dela. Sem rota, nenhum.
      const ts = trechosDaRota();
      url = "/api/posicoes?" + (ts.length ? ts.map((t) => `trecho=${encodeURIComponent(t)}`).join("&") : "trecho=");
    } else {
      const area = areaDosOnibus();
      url = "/api/posicoes" + (area ? `?bbox=${area}` : "");
    }
    try {
      const dados = await pedirJSON(url);
      if (meu !== pedidoFrota) return; // chegou um pedido mais novo
      const i = Object.fromEntries(dados.campos.map((c, k) => [c, k]));
      const agora = performance.now();
      const novos = new Map();
      dados.veiculos.forEach((x) => {
        const prefixo = x[i.prefixo];
        const para = [x[i.lon], x[i.lat]];
        const antigo = frota.veiculos.get(prefixo);
        novos.set(prefixo, {
          linha: x[i.linha],
          idLinha: x[i.id_linha],
          destino: x[i.destino],
          horario: x[i.horario],
          acessivel: x[i.acessivel],
          paradoDesde: i.parado_desde === undefined ? 0 : x[i.parado_desde],
          de: antigo ? posicaoAnimada(antigo, agora) : para,
          para,
        });
      });
      const primeiraVez = frota.online !== true;
      frota.online = true;
      frota.veiculos = novos;
      frota.coletadoEm = new Date(dados.coletado_em);
      frota.totalCidade = dados.total_cidade;
      frota.paradosCidade = dados.parados_cidade || 0;
      frota.referenciaGPS = dados.referencia_gps || 0;
      frota.inicioAnimacao = agora;
      frota.daLinha = daLinha;
      frota.daRota = daRota;
      vigiarFrota();
      desenharFrota();
      aoMudarFrota();
      if (primeiraVez && estado.situacaoParadas === "erro") buscarParadas();
    } catch (e) {
      if (meu !== pedidoFrota) return;
      // Sem dado novo, nenhum ônibus fica no mapa: posição velha seria inventar.
      frota.online = false;
      frota.veiculos = new Map();
      desenharFrota();
      aoMudarFrota();
    }
  }

  // Tira do mapa o que ficou velho e avisa na tela. Roda a cada coleta e a
  // cada 5 s, porque o aviso da coleta seguinte pode nunca chegar (SPTrans
  // fora do ar): sem isso o mapa ficaria parado, parecendo atual. Devolve
  // se algo mudou.
  function vigiarFrota() {
    const antes = frota.veiculos.size;
    const eraVelha = frota.velha;
    if (frota.online === true && frota.coletadoEm) {
      frota.velha = agoraServidor() - frota.coletadoEm.getTime() > COLETA_VELHA_MS;
      if (frota.velha) frota.veiculos = new Map();
      else frota.veiculos.forEach((v, p) => { if (idadeDaPosicao(v) > GPS_VELHO_S) frota.veiculos.delete(p); });
    }
    mostrarAvisoAoVivo();
    return frota.veiculos.size !== antes || frota.velha !== eraVelha;
  }

  const avisoAoVivo = document.getElementById("aviso-ao-vivo");
  function mostrarAvisoAoVivo() {
    let texto = "";
    if (frota.online === false) {
      texto = "Sem conexão com o servidor agora. Os ônibus voltam ao mapa assim que ela voltar.";
    } else if (frota.coletadoEm) {
      const idade = agoraServidor() - frota.coletadoEm.getTime();
      if (idade > COLETA_VELHA_MS) {
        texto = `A SPTrans não manda posições novas desde ${hora(frota.coletadoEm)}. Tiramos os ônibus do mapa para nenhum aparecer no lugar errado.`;
      } else if (idade > COLETA_ATRASADA_MS) {
        texto = `Posições atrasadas: as últimas da SPTrans são das ${horaSeg(frota.coletadoEm)}. Os ônibus podem já ter andado.`;
      }
    }
    avisoAoVivo.textContent = texto;
    avisoAoVivo.hidden = !texto;
  }

  function aoMudarFrota() {
    mostrarAvisoAoVivo();
    atualizarRodape();
    mostrarPertoAgora();
    mostrarCidade();
    if (estado.modo === "linha") mostrarLinha();
  }

  async function buscarGrudados() {
    try {
      const dados = await pedirJSON("/api/comboios");
      grudados.pronto = dados.pronto;
      grudados.lista = dados.comboios;
      grudados.prefixos = new Set(dados.comboios.flatMap((c) => c.prefixos));
    } catch (e) {
      grudados.pronto = false;
      grudados.lista = [];
      grudados.prefixos = new Set();
    }
    desenharFrota();
    mostrarCidade();
    if (estado.modo === "linha") mostrarLinha();
  }

  const rodape = document.getElementById("rodape");
  function atualizarRodape() {
    if (frota.online === false) {
      rodape.textContent = "Sem conexão com os dados da SPTrans agora. Tentando de novo a cada 15 segundos.";
      return;
    }
    if (!frota.coletadoEm) return;
    rodape.textContent =
      `Dados ao vivo da SPTrans: posições coletadas às ${horaSeg(frota.coletadoEm)}; horários de chegada são a previsão da própria SPTrans. ` +
      "Sua localização só vai para o nosso servidor para buscar os ônibus da área e calcular rotas, e não é guardada.";
  }

  let esperaMovimento = null;
  mapa.on("moveend", () => {
    clearTimeout(esperaMovimento);
    esperaMovimento = setTimeout(() => { buscarFrota(); buscarParadasMapa(); }, 400);
  });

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

  function definirCentro(coord, situacao, precisao) {
    if (estado.modo === "linha") fecharLinha({ semVoar: true });
    estado.centro = coord;
    estado.voce = situacao === "usuario" ? { coord, precisao } : null;
    estado.parada = null;
    estado.paradas = [];
    estado.paradaAvulsa = null;
    estado.previsoes = new Map();
    atualizarFonte("voce", geoVoce());
    atualizarFonte("paradas", geoParadas());
    marcarParadaNoMapa(null);
    mostrarEstadoLocal(situacao, precisao);
    buscarParadas();
    mostrarPertoAgora();
    if (estado.modo === "perto") voar({ center: coord, zoom: 15.5 });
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
      atualizarFonte("voce", geoVoce());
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

  // ---------- Paradas e previsão (SPTrans) ----------

  async function buscarParadas(tentativa) {
    tentativa = tentativa || 0;
    const alvo = estado.centro;
    if (tentativa === 0) {
      estado.situacaoParadas = "carregando";
      mostrarParadas();
    }
    try {
      const area = caixaEmVolta(alvo, RAIO_PARADAS).map((n) => n.toFixed(5)).join(",");
      const dados = await pedirJSON(`/api/paradas?bbox=${area}`);
      if (estado.centro !== alvo) return; // a pessoa mudou de lugar no meio do caminho
      estado.paradas = dados.paradas
        .map((p) => ({ ...p, distancia: Math.round(metros([p.lon, p.lat], alvo)) }))
        .filter((p) => p.distancia <= RAIO_PARADAS)
        .sort((a, b) => a.distancia - b.distancia)
        .slice(0, MAX_PARADAS);
      estado.situacaoParadas = "ok";
      estado.fonteParadas = dados.fonte;
      buscarParadasMapa();
      // A SPTrans demorou com algumas linhas: o resto chega no cache do servidor.
      if (!dados.completo && tentativa < 3) setTimeout(() => buscarParadas(tentativa + 1), 4000);
      await buscarPrevisoes();
    } catch (e) {
      if (estado.centro !== alvo) return;
      if (estado.situacaoParadas !== "ok") estado.situacaoParadas = "erro";
      mostrarParadas();
    }
  }

  async function buscarPrevisoes() {
    const paradas = estado.paradas;
    await Promise.all(paradasListadas().map(async (p) => {
      try {
        const dados = await pedirJSON(`/api/previsao?parada=${p.codigo}`);
        estado.previsoes.set(p.codigo, { linhas: dados.linhas, recebidoEm: agoraServidor() });
      } catch (e) {
        estado.previsoes.set(p.codigo, { erro: true });
      }
    }));
    if (paradas !== estado.paradas) return;
    mostrarParadas();
    if (estado.modo === "linha") mostrarLinha();
  }

  // Minutos que faltam agora, descontando o tempo desde que a previsão chegou.
  function restante(minutos, recebidoEm) {
    return Math.max(0, minutos - Math.floor((agoraServidor() - recebidoEm) / 60000));
  }

  const listaParadas = document.getElementById("paradas");
  const relogio = document.getElementById("relogio");

  function tempo(min) {
    if (min <= 0) return el("span", { class: "chegada__min chegada__min--agora" }, "chegando");
    return el("span", { class: "chegada__min", html: `${min}<small>min</small>` });
  }

  const nomeDaParada = (p) => nomeProprio(p.nome || p.endereco || `Parada ${p.codigo}`);

  function chegadasDaParada(p) {
    const prev = estado.previsoes.get(p.codigo);
    if (!prev) return el("p", { class: "vazio" }, "Buscando a previsão da SPTrans…");
    if (prev.erro) return el("p", { class: "vazio" }, "A SPTrans não respondeu a previsão desta parada agora.");
    // A previsão nova chega a cada 30 s; se parou de chegar, a velha não fica.
    if (agoraServidor() - prev.recebidoEm > 120000) return el("p", { class: "vazio" }, "Previsão desatualizada. Buscando de novo na SPTrans…");
    if (!prev.linhas.length) return el("p", { class: "vazio" }, "A SPTrans não prevê nenhum ônibus aqui nos próximos minutos.");

    return el("ul", { class: "chegadas" }, prev.linhas.map((l) => {
      const os = l.onibus.map((o) => ({ ...o, r: restante(o.minutos, prev.recebidoEm) }));
      const [primeiro, segundo] = os;
      const juntos = segundo && segundo.r - primeiro.r <= 2;
      const depois = juntos ? os[2] : segundo;
      const filhos = [
        chipLinha({ id: l.id, letreiro: l.letreiro, destino: l.destino }, true),
        el("span", { class: "chegada__destino" }, nomeProprio(l.destino)),
        el("span", { class: "chegada__tempo" },
          tempo(primeiro.r),
          el("span", { class: "chegada__oficial" }, `às ${primeiro.chegada}`)),
      ];
      if (juntos) {
        filhos.push(el("p", { class: "chegada__aviso" },
          `Vêm 2 juntos, em ${primeiro.r} e ${segundo.r} min.` +
          (depois ? ` Depois deles, o próximo só em ${depois.r} min.` : " Depois deles, a SPTrans ainda não prevê outro.")));
      } else if (depois) {
        filhos[1].append(el("span", { class: "chegada__oficial" }, `próximo em ${depois.r} min`));
      }
      return el("li", { class: "chegada" }, filhos);
    }));
  }

  function mostrarParadas() {
    listaParadas.replaceChildren();
    const recebidas = [...estado.previsoes.values()].filter((p) => p.recebidoEm);
    relogio.textContent = recebidas.length
      ? `Previsão da SPTrans de ${hora(new Date(Math.max(...recebidas.map((p) => p.recebidoEm))))}.`
      : "";

    if (estado.situacaoParadas === "carregando") {
      listaParadas.append(el("li", { class: "vazio" }, "Procurando as paradas daqui…"));
      return;
    }
    if (estado.situacaoParadas === "erro") {
      listaParadas.append(el("li", { class: "vazio" },
        frota.online === false ? "Sem conexão com os dados da SPTrans agora." : "Não deu para buscar as paradas agora. Tentando de novo em instantes."));
      return;
    }
    if (!paradasListadas().length) {
      listaParadas.append(el("li", { class: "vazio" }, estado.fonteParadas === "gtfs"
        ? `Nenhuma parada de ônibus a menos de ${RAIO_PARADAS} m daqui.`
        : `A SPTrans não informa todas as paradas da cidade, e nenhuma das que ela informa fica a menos de ${RAIO_PARADAS} m daqui.`));
      return;
    }

    paradasListadas().forEach((p) => {
      const aPe = Math.max(1, Math.round(p.distancia / 80));
      const ativa = estado.parada === p.codigo;
      listaParadas.append(el("li", { class: "parada" + (ativa ? " parada--ativa" : ""), id: `parada-${p.codigo}` },
        el("button", {
          type: "button",
          class: "parada__cabeca",
          "aria-pressed": String(ativa),
          "aria-label": `${nomeDaParada(p)}, a ${km(p.distancia)}. Mostrar no mapa.`,
          onclick: () => selecionarParada(p.codigo, { voar: true }),
        },
          el("span", { class: "parada__nome" }, nomeDaParada(p)),
          el("span", { class: "parada__distancia" }, p.distancia <= 2000 ? `${p.distancia} m, ${aPe} min a pé` : `a ${km(p.distancia)}`)),
        p.nome && p.endereco ? el("p", { class: "parada__endereco" }, nomeProprio(p.endereco)) : null,
        chegadasDaParada(p)));
    });
  }

  // Abre qualquer parada em "Perto de você", mesmo longe: ela entra no topo
  // da lista e a previsão dela é buscada.
  function abrirParada(p, voarAte) {
    if (!p) return;
    const conhecida = paradasListadas().some((x) => x.codigo === p.codigo);
    if (!conhecida) {
      estado.paradaAvulsa = { ...p, distancia: Math.round(metros([p.lon, p.lat], estado.centro)) };
    }
    if (estado.modo !== "perto") trocarModo("perto", { semVoar: true });
    atualizarFonte("paradas", geoParadas());
    selecionarParada(p.codigo, { rolar: true, voar: voarAte });
    if (!conhecida) buscarPrevisoes();
  }

  function selecionarParada(codigo, opcoes) {
    estado.parada = estado.parada === codigo && !opcoes.rolar ? null : codigo;
    marcarParadaNoMapa(estado.parada);
    mostrarParadas();
    const p = paradasListadas().find((x) => x.codigo === codigo);
    if (estado.parada && opcoes.voar && p) voar({ center: [p.lon, p.lat], zoom: 17 });
    if (estado.parada && opcoes.rolar) {
      if (celular() && alturaFolha === "baixa") mudarAltura("meia");
      const item = document.getElementById(`parada-${codigo}`);
      if (item) item.scrollIntoView({ block: "start", behavior: menosMovimento ? "auto" : "smooth" });
    }
  }

  // ---------- Rodando perto agora ----------

  const pertoReal = document.getElementById("perto-real");
  const blocoLinhasPerto = document.getElementById("bloco-linhas-perto");
  const listaLinhasPerto = document.getElementById("linhas-perto");

  function mostrarPertoAgora() {
    const onde = estado.voce ? "de você" : "da Sé";
    if (frota.online !== true || frota.velha) {
      pertoReal.textContent = frota.online === false || frota.velha ? "Sem posição nova da SPTrans agora." : "";
      blocoLinhasPerto.hidden = true;
      return;
    }
    if (frota.daLinha || frota.daRota) {
      // Na memória só estão os ônibus de uma linha ou da rota: a conta de
      // "perto" sairia errada. Ela volta com a próxima busca nesta aba.
      pertoReal.textContent = `Atualizando os ônibus perto ${onde}…`;
      blocoLinhasPerto.hidden = true;
      return;
    }
    const porLinha = new Map();
    let total = 0;
    let parados = 0;
    frota.veiculos.forEach((v) => {
      const d = metros(v.para, estado.centro);
      if (d > RAIO_PERTO) return;
      if (v.paradoDesde) { parados += 1; return; } // está ali, mas não rodando
      total += 1;
      const l = porLinha.get(v.idLinha) || { id: v.idLinha, letreiro: v.linha, destino: v.destino, n: 0, maisPerto: Infinity };
      l.n += 1;
      l.maisPerto = Math.min(l.maisPerto, d);
      porLinha.set(v.idLinha, l);
    });
    pertoReal.textContent = (total === 0
      ? `Nenhum ônibus rodando a menos de 1 km ${onde} agora`
      : `${plural(total, "ônibus rodando", "ônibus rodando")} a menos de 1 km ${onde} agora`) +
      (parados ? ` e ${plural(parados, "parado", "parados")} há 10 min ou mais.` : ".");

    const linhas = [...porLinha.values()].sort((a, b) => a.maisPerto - b.maisPerto).slice(0, 10);
    blocoLinhasPerto.hidden = linhas.length === 0;
    listaLinhasPerto.replaceChildren(...linhas.map((l) =>
      el("li", {},
        el("button", {
          type: "button",
          class: "linha-perto",
          "aria-label": `Linha ${l.letreiro} para ${nomeProprio(l.destino)}. Ver a linha.`,
          onclick: () => abrirLinha(l),
        },
          chipLinha(l, false),
          el("span", { class: "linha-perto__destino" }, nomeProprio(l.destino)),
          el("span", { class: "linha-perto__distancia" }, `a ${Math.round(l.maisPerto / 10) * 10} m`)))));
  }

  // ---------- Tela da linha ----------

  const detalhe = document.getElementById("linha-detalhe");
  let enquadrarAoChegar = false;

  function abrirLinha(l) {
    if (estado.modo !== "linha") estado.modoAntesDaLinha = estado.modo;
    estado.modo = "linha";
    estado.linha = { id: l.id, letreiro: l.letreiro, destino: l.destino };
    mostrarVista("linha");
    folha.scrollTop = 0;
    if (celular() && alturaFolha === "baixa") mudarAltura("meia");
    mostrarLinha();
    enquadrarAoChegar = true;
    Promise.all([buscarFrota(), buscarTrajeto()]).then(() => {
      if (!enquadrarAoChegar || estado.modo !== "linha") return;
      enquadrarAoChegar = false;
      enquadrarFrota();
    });
    document.getElementById("voltar").focus({ preventScroll: true });
  }

  const linhaParadas = document.getElementById("linha-paradas");

  async function buscarTrajeto() {
    const l = estado.linha;
    limparTrajeto();
    try {
      const dados = await pedirJSON(`/api/trajeto?linha=${encodeURIComponent(l.letreiro)}&destino=${encodeURIComponent(l.destino)}`);
      if (estado.linha !== l) return;
      estado.trajeto = dados;
    } catch (e) {
      return; // sem trajeto oficial: a tela fica só com os ônibus
    }
    atualizarFonte("trajeto", geoTrajeto());
    atualizarFonte("paradas", geoParadas());
    mostrarParadasDaLinha();
  }

  function limparTrajeto() {
    estado.trajeto = null;
    linhaParadas.replaceChildren();
    atualizarFonte("trajeto", geoTrajeto());
    atualizarFonte("paradas", geoParadas());
  }

  // Fica fora de mostrarLinha, que redesenha a cada coleta: senão a lista
  // aberta fecharia sozinha a cada 10 s.
  function mostrarParadasDaLinha() {
    const ps = estado.trajeto.paradas;
    if (!ps.length) return;
    const botao = (p) => el("button", { type: "button", onclick: () => abrirParada(p, true) }, nomeDaParada(p));
    const filhos = [];
    if (estado.voce) {
      const distancia = (p) => metros([p.lon, p.lat], estado.voce.coord);
      const perto = ps.reduce((a, b) => distancia(b) < distancia(a) ? b : a);
      filhos.push(el("p", {}, "Parada mais perto de você: ", botao(perto), `, a ${km(distancia(perto))}.`));
    }
    filhos.push(el("details", {},
      el("summary", {}, `${plural(ps.length, "parada", "paradas")} no caminho`),
      el("ol", {}, ps.map((p) => el("li", {}, botao(p))))));
    linhaParadas.replaceChildren(...filhos);
  }

  function enquadrarFrota() {
    const pts = [...frota.veiculos.values()].map((v) => v.para);
    if (estado.trajeto) pts.push(...estado.trajeto.desenho);
    if (estado.voce) pts.push(estado.voce.coord);
    if (!pts.length) return;
    const limites = pts.reduce((b, p) => b.extend(p), new maplibregl.LngLatBounds(pts[0], pts[0]));
    mapa.fitBounds(limites, { padding: 56, maxZoom: 15, duration: menosMovimento ? 0 : 900 });
  }

  function mostrarLinha() {
    const l = estado.linha;
    if (!l) return;
    const daLinha = [...frota.veiculos.values()].filter((v) => v.idLinha === l.id && !v.paradoDesde);
    const paradosDaLinha = [...frota.veiculos.values()].filter((v) => v.idLinha === l.id && v.paradoDesde).length;
    const grupos = grudados.lista.filter((c) => c.id_linha === l.id);
    const nasParadas = paradasListadas()
      .map((p) => {
        const prev = estado.previsoes.get(p.codigo);
        const linha = prev && prev.linhas && prev.linhas.find((x) => x.id === l.id);
        return linha ? { p, r: restante(linha.onibus[0].minutos, prev.recebidoEm), chegada: linha.onibus[0].chegada } : null;
      })
      .filter(Boolean);

    let agora;
    if (frota.online === false || frota.velha) agora = "Sem posição nova da SPTrans agora.";
    else if (frota.online === true && frota.daLinha === l.id) {
      agora = daLinha.length
        ? `${plural(daLinha.length, "ônibus rodando", "ônibus rodando")} agora neste sentido.`
        : "Nenhum ônibus desta linha rodando neste sentido agora.";
      if (paradosDaLinha) {
        agora += (paradosDaLinha === 1 ? " Outro está parado" : ` Outros ${numero(paradosDaLinha)} estão parados`) +
          " no mesmo lugar há 10 min ou mais (em cinza no mapa).";
      }
      if (grupos.length) {
        const n = grupos.reduce((s, c) => s + c.prefixos.length, 0);
        agora += ` ${n} deles andam grudados, em ${plural(grupos.length, "grupo", "grupos")}.`;
      }
    } else agora = "Buscando os ônibus desta linha…";

    detalhe.replaceChildren(...[
      el("div", { class: "linha-detalhe__cabeca" },
        chipLinha(l, false),
        el("div", {},
          el("h1", { id: "titulo-linha" }, `Para ${nomeProprio(l.destino)}`),
          el("p", {}, "No mapa, só o caminho e os ônibus desta linha neste sentido."))),
      el("p", { class: "linha-detalhe__agora" }, agora),
      nasParadas.length ? el("h2", {}, estado.voce ? "Nas paradas perto de você" : "Nas paradas perto da Sé") : null,
      nasParadas.length ? el("ul", { class: "perto-linha" }, nasParadas.map(({ p, r, chegada }) =>
        el("li", {},
          el("button", { type: "button", onclick: () => { fecharLinha({ semVoar: true }); selecionarParada(p.codigo, { voar: true, rolar: true }); } },
            `${nomeDaParada(p)}, ${p.distancia} m`),
          el("span", {}, r === 0 ? "chegando" : `${r} min (às ${chegada})`)))) : null,
    ].filter(Boolean));
  }

  function fecharLinha(opcoes) {
    estado.linha = null;
    enquadrarAoChegar = false;
    trocarModo(estado.modoAntesDaLinha, opcoes);
  }
  document.getElementById("voltar").addEventListener("click", () => fecharLinha({}));
  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape" && estado.modo === "linha") fecharLinha({});
  });

  // ---------- A cidade ----------

  const frotaAgora = document.getElementById("frota-agora");
  const listaGrudados = document.getElementById("comboios");

  function mostrarCidade() {
    if (frota.online === false || frota.velha) frotaAgora.textContent = "Sem posição nova da SPTrans agora.";
    else if (frota.totalCidade) {
      const rodando = frota.totalCidade - frota.paradosCidade;
      frotaAgora.textContent = `${numero(rodando)} ônibus rodando agora, segundo a SPTrans.` +
        (frota.paradosCidade ? ` Outros ${numero(frota.paradosCidade)} estão parados no mesmo lugar há 10 min ou mais (em cinza no mapa).` : "");
    }

    listaGrudados.replaceChildren();
    if (frota.online !== true) return;
    if (!grudados.pronto && !grudados.lista.length) {
      listaGrudados.append(el("li", { class: "vazio" }, "O servidor acabou de começar a observar os ônibus. Em uns 5 minutos dá para saber quem está andando grudado."));
      return;
    }
    if (!grudados.lista.length) {
      listaGrudados.append(el("li", { class: "vazio" }, "Nenhum grupo de ônibus andando grudado agora."));
      return;
    }
    const total = grudados.lista.length;
    listaGrudados.append(el("li", { class: "comboios__total" },
      `${plural(total, "grupo", "grupos")} agora` + (total > 15 ? "; os 15 mais cheios e colados:" : ":")));
    grudados.lista.slice(0, 15).forEach((c) => {
      const l = { id: c.id_linha, letreiro: c.linha, destino: c.destino };
      listaGrudados.append(el("li", {},
        el("button", {
          type: "button",
          class: "comboio",
          onclick: () => {
            abrirLinha(l);
            enquadrarAoChegar = false;
            voar({ center: [c.lon, c.lat], zoom: 15.5 });
          },
        },
          chipLinha(l, false),
          el("span", {},
            // A SPTrans encaixa as posições em pontos do trajeto: abaixo de
            // 50 m, a distância exata não é confiável.
            c.distancia_m < 50
              ? `${c.prefixos.length} ônibus a menos de 50 m um do outro`
              : `${c.prefixos.length} ônibus a até ${c.distancia_m} m um do outro`,
            el("span", { class: "comboio__onde" }, `Para ${nomeProprio(c.destino)}`)))));
    });
  }

  // ---------- Para onde vamos ----------
  // A rota sai do nosso servidor, calculada com as linhas e horários oficiais
  // (GTFS). A IA só explica a rota escolhida, e o servidor descarta a
  // explicação se ela citar uma linha que não está na rota.

  const ir = {
    estado: null,              // /api/viagem/estado
    destino: null,             // { nome, endereco, lat, lon }
    esperandoRotas: false,     // a rota falhou porque o servidor ainda não tinha as linhas
    saindoDe: null,            // "voce" | "se"
    opcoes: [],
    escolhida: 0,
    explicacoes: new Map(),    // índice -> "carregando" | { texto, modelo } | { erro }
    aoVivo: new Map(),         // índice -> { minutos, recebidoEm } (previsão SPTrans do 1º ônibus)
    calculadaEm: null,         // Date (relógio do servidor) em que a rota foi calculada
    embarquePassou: false,     // como estava na última vez que a rota foi desenhada
  };
  const formIr = document.getElementById("form-ir");
  const campoDestino = document.getElementById("campo-destino");
  const avisoIr = document.getElementById("ir-aviso");
  const listaLugares = document.getElementById("ir-lugares");
  const caixaRotas = document.getElementById("ir-rotas");

  // Como pedirJSON, mas devolve a mensagem que a API manda no erro.
  async function pedirAPI(url, opcoes) {
    const resp = await fetch(url, { cache: "no-store", ...(opcoes || {}) });
    acertarRelogio(resp);
    let dados = null;
    try { dados = await resp.json(); } catch (e) { /* corpo sem JSON */ }
    if (!resp.ok) {
      const erro = new Error((dados && dados.mensagem) || "O servidor não respondeu agora.");
      erro.status = resp.status;
      throw erro;
    }
    return dados;
  }

  async function carregarEstadoIr() {
    try { ir.estado = await pedirJSON("/api/viagem/estado"); } catch (e) { ir.estado = null; }
    const e = ir.estado;
    avisoIr.textContent =
      !e ? "Sem conexão com o nosso servidor agora." :
      e.rotas === "sem_gtfs" ? "As linhas e horários oficiais (GTFS) ainda não foram instalados no servidor. Dá para buscar o lugar, mas a rota ainda não sai." :
      e.rotas === "carregando" ? "Carregando as linhas e horários oficiais…" :
      e.rotas === "erro" ? "Não deu para ler as linhas e horários oficiais." : "";
    if (e && e.rotas === "carregando") setTimeout(carregarEstadoIr, 3000);
    // Destino escolhido antes das linhas estarem prontas: calcula agora.
    if (e && e.rotas === "ok" && ir.esperandoRotas && ir.destino) escolherDestino(ir.destino);
  }

  formIr.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const q = campoDestino.value.trim();
    if (q.length < 3) return;
    campoDestino.blur(); // no celular, fecha o teclado
    ir.destino = null;
    ir.opcoes = [];
    caixaRotas.replaceChildren();
    limparRotaNoMapa();
    buscarFrota(); // sem rota, nenhum ônibus
    listaLugares.replaceChildren(el("li", { class: "vazio" }, "Procurando…"));
    buscaCorrigida = null;
    try {
      const dados = await pedirAPI(`/api/lugares?q=${encodeURIComponent(q)}`);
      buscaCorrigida = dados.corrigido || null;
      mostrarLugares(dados.lugares);
      if (dados.lugares.length === 1) escolherDestino(dados.lugares[0]);
    } catch (e) {
      listaLugares.replaceChildren(el("li", { class: "vazio" }, e.message));
    }
  });

  const km = (m) => m < 1000 ? `${Math.round(m / 10) * 10} m` : `${(m / 1000).toLocaleString("pt-BR", { maximumFractionDigits: 1 })} km`;

  // Texto que o servidor buscou no lugar do digitado (erro de digitação).
  let buscaCorrigida = null;

  function mostrarLugares(lugares) {
    if (!lugares.length) {
      listaLugares.replaceChildren(el("li", { class: "vazio" },
        "Não achamos esse lugar na Grande São Paulo. Tente de outro jeito, por exemplo com o nome da rua e o número."));
      return;
    }
    const daqui = estado.voce ? estado.voce.coord : estado.centro;
    const correcao = buscaCorrigida
      ? [el("li", { class: "vazio" }, "Mostrando resultados para ", el("strong", {}, buscaCorrigida), ".")]
      : [];
    listaLugares.replaceChildren(...correcao, ...lugares.map((l) => {
      const escolhido = ir.destino && ir.destino.lat === l.lat && ir.destino.lon === l.lon;
      return el("li", {},
        el("button", {
          type: "button",
          class: "lugar",
          "aria-pressed": String(!!escolhido),
          onclick: () => escolherDestino(l),
        },
          el("span", { class: "lugar__nome" }, l.nome),
          el("span", { class: "lugar__endereco" }, [l.endereco, `a ${km(metros(daqui, [l.lon, l.lat]))}`].filter(Boolean).join(" · "))));
    }));
  }

  async function escolherDestino(l) {
    ir.destino = l;
    ir.esperandoRotas = false;
    mostrarLugares([l]); // fica só o escolhido
    const origem = estado.voce ? estado.voce.coord : estado.centro;
    ir.saindoDe = estado.voce ? "voce" : "se";
    caixaRotas.replaceChildren(el("p", { class: "vazio" }, "Calculando a rota com as linhas e horários oficiais…"));
    try {
      const de = `${origem[1].toFixed(6)},${origem[0].toFixed(6)}`;
      const para = `${l.lat.toFixed(6)},${l.lon.toFixed(6)}`;
      const dados = await pedirAPI(`/api/rota?de=${de}&para=${para}`);
      if (ir.destino !== l) return;
      ir.opcoes = dados.opcoes;
      ir.escolhida = 0;
      ir.explicacoes = new Map();
      ir.aoVivo = new Map();
      ir.calculadaEm = new Date(agoraServidor());
      mostrarRotas();
      if (ir.opcoes.length) {
        desenharRota(true);
        buscarAoVivo(0);
      }
      buscarFrota(); // ônibus das linhas desta rota
    } catch (e) {
      if (ir.destino !== l) return;
      ir.esperandoRotas = e.status === 503;
      caixaRotas.replaceChildren(el("p", { class: "vazio" }, e.message));
    }
  }

  const corTrecho = (t) => t.modo === "onibus" || !t.linha || !t.linha.cor ? TINTA : `#${t.linha.cor}`;
  const NOME_MODO = { onibus: "Ônibus", metro: "Metrô", trem: "Trem", outro: "Condução" };

  // No GTFS da SPTrans o metrô e a CPTM vêm como "METRÔ L4", "CPTM L07",
  // "METRÔ 15": fica só o número, como nas placas das estações.
  const numeroTrilho = (codigo) => codigo.replace(/^\s*(METR[ÔO]|CPTM)\s*/i, "").replace(/^L0*/i, "");

  // Texto legível sobre a cor da linha. O GTFS da SPTrans manda texto branco
  // para todas, inclusive a amarela (Linha 4) e a prata (Linha 15).
  function corDoTexto(hex) {
    const n = parseInt(hex, 16);
    const luz = 0.299 * (n >> 16) + 0.587 * ((n >> 8) & 255) + 0.114 * (n & 255);
    return luz > 150 ? TINTA : "#ffffff";
  }

  function chipConducao(t) {
    if (t.modo === "onibus") return el("span", { class: "linha" }, t.linha.codigo);
    const fundo = t.linha.cor ? `#${t.linha.cor}` : TINTA;
    const texto = t.linha.cor ? corDoTexto(t.linha.cor) : "#ffffff";
    return el("span", {
      class: "linha linha--trilho",
      style: `background:${fundo};color:${texto}`,
      "aria-label": `Linha ${numeroTrilho(t.linha.codigo)}`,
    }, numeroTrilho(t.linha.codigo));
  }

  function tituloConducao(t) {
    const sentido = nomeProprio(t.linha.destino || t.linha.nome);
    if (t.modo === "onibus") return `Ônibus, sentido ${sentido}`;
    return `${NOME_MODO[t.modo] || "Condução"} Linha ${numeroTrilho(t.linha.codigo)}, sentido ${sentido}`;
  }

  const minutosEntre = (a, b) => Math.max(1, Math.round((new Date(b) - new Date(a)) / 60000));
  const horaISO = (iso) => hora(new Date(iso));
  const nomeLocal = (l) => l.nome === "Destino" ? ir.destino.nome : l.nome === "Você" ? (ir.saindoDe === "voce" ? "onde você está" : "a Sé") : nomeProprio(l.nome);

  function resumoOpcao(op) {
    const partes = [`${op.minutos} min`];
    partes.push(op.conducoes === 0 ? "só a pé" : plural(op.conducoes, "condução", "conduções"));
    if (op.conducoes > 0 && op.caminhada_m >= 50) partes.push(`${km(op.caminhada_m)} a pé`);
    return partes.join(" · ");
  }

  function detalheTrecho(t, i, primeiraConducao) {
    if (t.modo === "a_pe") {
      const min = minutosEntre(t.saida, t.chegada);
      // Mesmo nome nas duas pontas: baldeação dentro da estação ou do ponto.
      const texto = t.de.nome === t.para.nome
        ? `Troque de linha em ${nomeLocal(t.para)} (${min} min a pé)`
        : `Ande ${min} min (${km(t.metros)}) até ${nomeLocal(t.para)}`;
      return el("li", { class: "trecho trecho--a-pe" },
        el("span", { class: "trecho__marca", "aria-hidden": "true" }),
        el("div", {}, el("p", { class: "trecho__titulo" }, texto)));
    }
    const vivo = i === primeiraConducao ? ir.aoVivo.get(ir.escolhida) : null;
    return el("li", { class: "trecho" },
      el("span", { class: "trecho__marca", style: `background:${corTrecho(t)}`, "aria-hidden": "true" }),
      el("div", {},
        el("p", { class: "trecho__titulo" },
          chipConducao(t), " ",
          el("span", {}, tituloConducao(t))),
        el("p", {}, `Suba em ${nomeLocal(t.de)} às ${horaISO(t.saida)}.`),
        el("p", {}, `Desça em ${nomeLocal(t.para)} às ${horaISO(t.chegada)}, ${plural(t.paradas, "parada", "paradas")} depois.`),
        vivo ? el("p", { class: "trecho__vivo" },
          `Agora, pela SPTrans: o próximo ${t.linha.codigo} chega nessa parada em ${restante(vivo.minutos, vivo.recebidoEm)} min.`) : null));
  }

  function blocoIA() {
    if (!ir.estado || !ir.estado.ia) return null;
    const ex = ir.explicacoes.get(ir.escolhida);
    if (!ex) {
      return el("div", { class: "ia" },
        el("button", { type: "button", class: "ia__botao", onclick: () => explicarOpcao(ir.escolhida) }, "Explicar com IA"),
        el("p", { class: "ia__nota" }, "A IA (Gemini, do Google) recebe só esta rota: linhas, paradas e horários. Sua localização não vai."));
    }
    if (ex === "carregando") return el("div", { class: "ia" }, el("p", { class: "vazio" }, "A IA está escrevendo a explicação…"));
    if (ex.erro) return el("div", { class: "ia" }, el("p", { class: "ia__erro" }, ex.erro));
    return el("div", { class: "ia" },
      el("h3", {}, "Explicado pela IA"),
      ex.texto.split(/\n+/).filter((l) => l.trim()).map((l) => el("p", {}, l.trim())),
      el("p", { class: "ia__nota" }, `Escrito por ${ex.modelo || "Gemini"} a partir da rota acima. Se algo não bater, vale a rota acima.`));
  }

  // Hora de pegar a primeira condução da opção (null se é só a pé).
  function embarqueDe(op) {
    const t = op && op.trechos.find((x) => x.modo !== "a_pe");
    return t ? new Date(t.saida) : null;
  }
  // 1 min de folga: o ônibus da tabela raramente sai no segundo exato.
  function embarqueJaPassou(op) {
    const embarque = embarqueDe(op);
    return Boolean(embarque) && agoraServidor() > embarque.getTime() + 60000;
  }

  function mostrarRotas() {
    const calculada = hora(ir.calculadaEm || new Date(agoraServidor()));
    const filhos = [el("p", { class: "ir-origem" },
      ir.saindoDe === "voce" ? `Saindo de onde você estava às ${calculada}.` : `Sem sua localização: saindo da Sé às ${calculada}.`)];
    if (!ir.opcoes.length) {
      filhos.push(el("p", { class: "vazio" },
        "Pelos horários oficiais, não há como chegar lá saindo agora (as linhas daqui podem não estar rodando a esta hora)."));
      caixaRotas.replaceChildren(...filhos);
      return;
    }
    if (ir.opcoes.length > 1) {
      filhos.push(el("ul", { class: "opcoes" }, ir.opcoes.map((op, i) =>
        el("li", {}, el("button", {
          type: "button",
          class: "opcao",
          "aria-pressed": String(i === ir.escolhida),
          onclick: () => {
            ir.escolhida = i;
            mostrarRotas();
            desenharRota(true);
            buscarFrota();
            if (!ir.aoVivo.has(i)) buscarAoVivo(i);
          },
        },
          el("span", { class: "opcao__chegada" }, `Chega ${horaISO(op.chegada)}`),
          el("span", { class: "opcao__resumo" }, resumoOpcao(op)),
          el("span", { class: "opcao__linhas" }, op.trechos.filter((t) => t.linha).map(chipConducao)))))));
    }
    const op = ir.opcoes[ir.escolhida];
    const primeira = op.trechos.findIndex((t) => t.modo === "onibus");
    // Não refaz sozinha: a pessoa pode já estar dentro do ônibus, lendo
    // onde descer. Só avisa e oferece refazer.
    ir.embarquePassou = embarqueJaPassou(op);
    if (ir.embarquePassou) {
      filhos.push(el("div", { class: "ir-aviso" },
        `Esta rota era para embarcar às ${hora(embarqueDe(op))}, e essa hora já passou. Se você ainda não embarcou, `,
        el("button", { type: "button", class: "ir-refazer", onclick: () => escolherDestino(ir.destino) }, "refaça a rota agora"),
        "."));
    }
    filhos.push(
      el("p", { class: "ir-total" }, `Chega às ${horaISO(op.chegada)}`, el("span", {}, resumoOpcao(op))),
      el("ol", { class: "trechos" }, op.trechos.map((t, i) => detalheTrecho(t, i, primeira))),
      el("p", { class: "ir-fonte" }, "Linhas, paradas e horários da tabela oficial (GTFS). O trânsito pode mudar os horários."),
      blocoIA());
    caixaRotas.replaceChildren(...filhos.filter(Boolean));
  }

  async function explicarOpcao(i) {
    ir.explicacoes.set(i, "carregando");
    mostrarRotas();
    try {
      const dados = await pedirAPI("/api/rota/explicar", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ destino: ir.destino.nome, opcao: ir.opcoes[i] }),
      });
      ir.explicacoes.set(i, dados);
    } catch (e) {
      ir.explicacoes.set(i, { erro: e.message });
    }
    mostrarRotas();
  }

  // Previsão ao vivo da SPTrans para o primeiro ônibus da rota, se a parada
  // do GTFS for a mesma da API Olho Vivo e a linha aparecer na previsão.
  async function buscarAoVivo(i) {
    const op = ir.opcoes[i];
    const t = op && op.trechos.find((x) => x.modo === "onibus");
    if (!t || !/^\d+$/.test(t.de.parada_id || "")) return;
    try {
      const dados = await pedirJSON(`/api/previsao?parada=${t.de.parada_id}`);
      if (ir.opcoes[i] !== op) return;
      const l = dados.linhas.find((x) => x.letreiro === t.linha.codigo);
      if (l) ir.aoVivo.set(i, { minutos: l.onibus[0].minutos, recebidoEm: agoraServidor() });
      else ir.aoVivo.delete(i); // a SPTrans não prevê mais essa linha aqui
    } catch (e) {
      if (ir.opcoes[i] !== op) return;
      ir.aoVivo.delete(i); // sem resposta: previsão antiga não fica na tela
    }
    if (ir.escolhida === i && estado.modo === "ir") mostrarRotas();
  }

  // Com uma rota na tela: previsão ao vivo nova a cada 20 s e aviso quando a
  // hora de embarcar passa.
  function vigiarRota() {
    if (estado.modo !== "ir" || !ir.opcoes.length) return;
    const passou = embarqueJaPassou(ir.opcoes[ir.escolhida]);
    if (passou !== ir.embarquePassou) mostrarRotas();
    if (!passou) buscarAoVivo(ir.escolhida);
  }

  function limparRotaNoMapa() {
    atualizarFonte("rota", colecao([]));
  }

  // Conduções de ônibus da opção escolhida, como a API pede ("linha|destino").
  function trechosDaRota() {
    const op = ir.opcoes[ir.escolhida];
    if (!op) return [];
    return op.trechos.filter((t) => t.modo === "onibus" && t.linha).map((t) => `${t.linha.codigo}|${t.linha.destino}`);
  }

  function desenharRota(enquadrar) {
    const op = ir.opcoes[ir.escolhida];
    if (!op) return;
    const feats = op.trechos.map((t) => ({
      type: "Feature",
      properties: { modo: t.modo, cor: corTrecho(t) },
      geometry: { type: "LineString", coordinates: t.desenho },
    }));
    feats.push(ponto([ir.destino.lon, ir.destino.lat], { destino: true }));
    atualizarFonte("rota", colecao(feats));
    if (!enquadrar) return;
    const pts = op.trechos.flatMap((t) => t.desenho);
    const limites = pts.reduce((b, p) => b.extend(p), new maplibregl.LngLatBounds(pts[0], pts[0]));
    mapa.fitBounds(limites, { padding: 56, maxZoom: 16, duration: menosMovimento ? 0 : 900 });
  }

  // ---------- Modos ----------

  const botaoPerto = document.getElementById("modo-perto");
  const botaoCidade = document.getElementById("modo-cidade");
  const botaoIr = document.getElementById("modo-ir");

  function mostrarVista(nome) {
    ["perto", "ir", "cidade", "linha"].forEach((v) => { document.getElementById(`vista-${v}`).hidden = v !== nome; });
    botaoPerto.setAttribute("aria-pressed", String(nome === "perto"));
    botaoIr.setAttribute("aria-pressed", String(nome === "ir"));
    botaoCidade.setAttribute("aria-pressed", String(nome === "cidade"));
    if (nome !== "ir") limparRotaNoMapa(); // a rota só aparece no mapa na aba dela
    if (nome !== "linha") limparTrajeto();
    paradasNoModo();
  }

  function trocarModo(novo, opcoes) {
    opcoes = opcoes || {};
    if (novo !== "linha") estado.linha = null;
    estado.modo = novo;
    mostrarVista(novo);
    folha.scrollTop = 0;
    if (novo === "ir") {
      carregarEstadoIr();
      if (ir.opcoes.length) desenharRota(true);
      else if (!celular()) campoDestino.focus({ preventScroll: true });
      buscarFrota();
      return;
    }
    if (opcoes.semVoar) { buscarFrota(); return; }
    // O fim do voo dispara "moveend", que busca os ônibus da área nova.
    if (novo === "perto") voar({ center: estado.centro, zoom: 15.5 });
    else voar({ center: CENTRO_CIDADE, zoom: 10.2 });
  }
  botaoPerto.addEventListener("click", () => trocarModo("perto"));
  botaoIr.addEventListener("click", () => trocarModo("ir"));
  botaoCidade.addEventListener("click", () => trocarModo("cidade"));

  // ---------- Atualização periódica ----------
  // Com a aba escondida, nada é buscado; ao voltar, tudo é buscado na hora.

  function aCada(ms, f) {
    setInterval(() => { if (!document.hidden) f(); }, ms);
  }

  // O servidor avisa cada coleta nova (a cada ~10 s) e os ônibus andam na
  // hora. Se o aviso cair, o navegador reconecta sozinho e, enquanto isso,
  // o site volta a perguntar a cada 15 s.
  const avisos = "EventSource" in window ? new EventSource("/api/eventos") : null;
  let ultimaColetaAvisada = "";
  if (avisos) {
    avisos.addEventListener("coleta", (e) => {
      if (e.data === ultimaColetaAvisada) return;
      ultimaColetaAvisada = e.data;
      if (!document.hidden) buscarFrota();
    });
  }
  aCada(15000, () => { if (!avisos || avisos.readyState !== EventSource.OPEN) buscarFrota(); });
  aCada(5000, () => { if (vigiarFrota()) { desenharFrota(); aoMudarFrota(); } });
  aCada(20000, vigiarRota);
  aCada(30000, buscarGrudados);
  aCada(30000, () => {
    if (estado.situacaoParadas !== "ok") buscarParadas();
    else buscarPrevisoes();
  });
  document.addEventListener("visibilitychange", () => {
    if (document.hidden) return;
    // Antes da resposta chegar, já tira o que ficou velho com a aba escondida.
    if (vigiarFrota()) { desenharFrota(); aoMudarFrota(); }
    vigiarRota();
    buscarFrota();
    buscarGrudados();
    if (estado.situacaoParadas === "ok") buscarPrevisoes();
    else buscarParadas();
  });

  // ---------- Início ----------

  mostrarParadas();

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
