// Dados SIMULADOS para desenhar o site antes de a coleta real começar.
// Nada aqui vem da SPTrans: linhas, números e posições são gerados com uma
// semente fixa, para a tela ficar igual a cada recarga.
(function () {
  "use strict";

  // Gerador pseudoaleatório com semente (mulberry32).
  function gerador(semente) {
    return function () {
      semente = (semente + 0x6d2b79f5) | 0;
      let t = Math.imul(semente ^ (semente >>> 15), 1 | semente);
      t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
      return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
    };
  }
  const aleatorio = gerador(20261211);
  const entre = (a, b) => a + aleatorio() * (b - a);
  const inteiro = (a, b) => Math.floor(entre(a, b + 1));
  const escolher = (lista) => lista[Math.floor(aleatorio() * lista.length)];

  // As 8 áreas operacionais da SPTrans, com as cores da pintura dos ônibus
  // (ajustadas para passar no teste de daltonismo).
  const REGIOES = [
    { id: 1, nome: "Noroeste", cor: "#6FA83A", centro: [-46.735, -23.47], destinos: ["Term. Pirituba", "Jd. Britânia", "Morro Doce"] },
    { id: 2, nome: "Norte", cor: "#1F4E9C", centro: [-46.615, -23.455], destinos: ["Term. Santana", "Jaçanã", "Jd. Brasil"] },
    { id: 3, nome: "Nordeste", cor: "#D9A400", centro: [-46.515, -23.495], destinos: ["Term. Penha", "Ermelino Matarazzo", "Itaim Paulista"] },
    { id: 4, nome: "Leste", cor: "#EC5B45", centro: [-46.445, -23.55], destinos: ["Term. Itaquera", "Guaianases", "Cid. Tiradentes"] },
    { id: 5, nome: "Sudeste", cor: "#0B6E3A", centro: [-46.565, -23.605], destinos: ["Term. Sacomã", "Vila Prudente", "São Mateus"] },
    { id: 6, nome: "Sul", cor: "#2AA3D8", centro: [-46.665, -23.69], destinos: ["Term. Santo Amaro", "Grajaú", "Jd. Ângela"] },
    { id: 7, nome: "Sudoeste", cor: "#A6305A", centro: [-46.755, -23.625], destinos: ["Term. Campo Limpo", "Capão Redondo", "Jd. São Luís"] },
    { id: 8, nome: "Oeste", cor: "#E37A12", centro: [-46.745, -23.55], destinos: ["Term. Lapa", "Butantã", "Rio Pequeno"] },
  ];
  const CENTRO = [-46.634, -23.549];
  const DESTINOS_CENTRO = ["Pça. da Sé", "Pq. Dom Pedro II", "Term. Bandeira", "Pça. Ramos de Azevedo", "Term. Princesa Isabel"];
  const RUAS = ["Av. Santo Amaro", "Rua da Consolação", "Av. Celso Garcia", "Av. Inajar de Souza", "Estr. do M'Boi Mirim", "Av. Rebouças", "Av. Aricanduva", "Av. do Estado"];

  // Trajeto curvo de "de" até "para", amostrado em n pontos.
  function trajeto(de, para, n) {
    const meio = [(de[0] + para[0]) / 2, (de[1] + para[1]) / 2];
    const dx = para[0] - de[0];
    const dy = para[1] - de[1];
    const curva = entre(-0.35, 0.35);
    const controle = [meio[0] - dy * curva, meio[1] + dx * curva];
    const pontos = [];
    for (let i = 0; i < n; i++) {
      const t = i / (n - 1);
      const a = (1 - t) * (1 - t);
      const b = 2 * (1 - t) * t;
      const c = t * t;
      pontos.push([
        a * de[0] + b * controle[0] + c * para[0],
        a * de[1] + b * controle[1] + c * para[1],
      ]);
    }
    return pontos;
  }

  function mediana(v) {
    const s = [...v].sort((a, b) => a - b);
    const m = Math.floor(s.length / 2);
    return s.length % 2 ? s[m] : (s[m - 1] + s[m]) / 2;
  }

  const linhas = [];
  const codigosUsados = new Set();
  REGIOES.forEach((regiao) => {
    const quantas = inteiro(4, 6);
    for (let i = 0; i < quantas; i++) {
      let codigo;
      do {
        const sufixoLetra = aleatorio() < 0.3 ? escolher(["A", "C", "M", "P"]) : String(inteiro(0, 9));
        codigo = `${regiao.id}${inteiro(10, 99)}${sufixoLetra}-10`;
      } while (codigosUsados.has(codigo));
      codigosUsados.add(codigo);

      const origem = [regiao.centro[0] + entre(-0.04, 0.04), regiao.centro[1] + entre(-0.03, 0.03)];
      const vaiAoCentro = aleatorio() < 0.7;
      const destinoRegiao = vaiAoCentro ? null : escolher(REGIOES.filter((r) => r.id !== regiao.id));
      const fim = vaiAoCentro
        ? [CENTRO[0] + entre(-0.012, 0.012), CENTRO[1] + entre(-0.01, 0.01)]
        : [destinoRegiao.centro[0] + entre(-0.03, 0.03), destinoRegiao.centro[1] + entre(-0.03, 0.03)];

      // Intervalos observados entre ônibus (minutos). Quanto maior a
      // "bagunça", mais longe da promessa eles ficam.
      const prometido = escolher([6, 8, 10, 12, 15, 20]);
      const baguna = entre(0.1, 1.1);
      const intervalos = [];
      for (let k = 0; k < 40; k++) {
        const v = prometido * (1 + (aleatorio() * 2 - 1) * baguna * 0.7 + (aleatorio() < baguna * 0.12 ? entre(0.6, 1.4) : 0));
        intervalos.push(Math.max(1, Math.round(v)));
      }

      linhas.push({
        codigo,
        regiao: regiao.id,
        origem: escolher(regiao.destinos),
        destino: vaiAoCentro ? escolher(DESTINOS_CENTRO) : escolher(destinoRegiao.destinos),
        prometido,
        minimo: Math.min(...intervalos),
        mediana: mediana(intervalos),
        maximo: Math.max(...intervalos),
        pontos: trajeto(origem, fim, 80),
        comboio: false,
      });
    }
  });

  // Índice de irregularidade: quanto a espera mais longa passa do prometido.
  linhas.forEach((l) => {
    l.irregularidade = l.maximo / l.prometido;
  });

  // Ônibus: posição t (0 a 1) ao longo do trajeto e velocidade.
  const onibus = [];
  let prefixo = 10000;
  linhas.forEach((l) => {
    const qtd = inteiro(5, 12);
    for (let i = 0; i < qtd; i++) {
      onibus.push({
        prefixo: String(prefixo++),
        linha: l.codigo,
        t: aleatorio(),
        sentido: aleatorio() < 0.5 ? 1 : -1,
        vms: entre(3.5, 6.5), // metros por segundo (13 a 23 km/h, típico de SP)
      });
    }
  });

  // Comboios: em algumas linhas irregulares, 2 ou 3 ônibus andando grudados.
  const candidatas = [...linhas].sort((a, b) => b.irregularidade - a.irregularidade).slice(0, 6);
  const comboios = [];
  candidatas.forEach((l) => {
    const grupo = onibus.filter((o) => o.linha === l.codigo).slice(0, inteiro(2, 3));
    const base = entre(0.2, 0.8);
    const sentido = grupo[0].sentido;
    const vms = grupo[0].vms;
    grupo.forEach((o, i) => {
      o.t = base + i * 0.003;
      o.sentido = sentido;
      o.vms = vms;
      o.comboio = true;
    });
    l.comboio = true;
    comboios.push({
      linha: l.codigo,
      quantidade: grupo.length,
      distanciaMetros: inteiro(120, 480),
      rua: escolher(RUAS),
      minutosJuntos: inteiro(6, 25),
      prefixos: grupo.map((o) => o.prefixo),
    });
  });

  // Por região: média de quanto a espera mais longa do dia passou da promessa.
  const regioes = REGIOES.map((r) => {
    const daRegiao = linhas.filter((l) => l.regiao === r.id);
    const excesso = daRegiao.reduce((s, l) => s + Math.max(0, l.maximo - l.prometido), 0) / daRegiao.length;
    const pior = [...daRegiao].sort((a, b) => b.irregularidade - a.irregularidade)[0];
    return { ...r, linhas: daRegiao.length, excessoMedio: Math.round(excesso * 10) / 10, pior: pior.codigo };
  });

  // Pontos de parada para a busca "meu ponto".
  const NOMES_PONTOS = [
    "Av. Paulista, 900 (Masp)",
    "Term. Lapa, plataforma B",
    "Av. Santo Amaro x R. Joaquim Floriano",
    "Pça. da Sé, lado da Catedral",
    "Av. Celso Garcia, 2100",
    "Term. Santana, plataforma 3",
  ];
  const pontos = NOMES_PONTOS.map((nome) => {
    const chegadas = [];
    const qtd = inteiro(3, 5);
    for (let i = 0; i < qtd; i++) {
      const l = escolher(linhas);
      const nossa = inteiro(1, 22);
      chegadas.push({ linha: l.codigo, destino: l.destino, nossa, oficial: Math.max(1, nossa + inteiro(-4, 6)) });
    }
    chegadas.sort((a, b) => a.nossa - b.nossa);
    return { nome, chegadas };
  });

  // ---------- Arredores do usuário ----------
  // Gera linhas, ônibus e paradas fictícias em volta de uma coordenada, para a
  // tela "perto de você" funcionar em qualquer lugar de SP antes da coleta real.
  // A semente vem da coordenada arredondada: o mesmo lugar gera os mesmos dados.
  // "rodada" muda a semente para gerar novas chegadas quando as antigas passam.
  // "ruas" (opcional): trajetos tirados das ruas do mapa; sem eles, usa curvas.
  function gerarArredores(lon, lat, rodada, ruas) {
    const r = gerador(Math.round(lat * 1000) * 7919 + Math.round(lon * 1000) + (rodada || 0) * 104729);
    const ent = (a, b) => a + r() * (b - a);
    const int = (a, b) => Math.floor(ent(a, b + 1));
    const esc = (lista) => lista[Math.floor(r() * lista.length)];

    const mLat = 111320;
    const mLon = 111320 * Math.cos((lat * Math.PI) / 180);
    const deslocar = (metros, angulo, de) => [
      (de || [lon, lat])[0] + (Math.cos(angulo) * metros) / mLon,
      (de || [lon, lat])[1] + (Math.sin(angulo) * metros) / mLat,
    ];
    const distancia = (a, b) => Math.hypot((a[0] - b[0]) * mLon, (a[1] - b[1]) * mLat);

    // Até 4 linhas que atravessam a vizinhança.
    const locais = [];
    const quantasLocais = ruas && ruas.length ? Math.min(4, ruas.length) : 4;
    for (let i = 0; i < quantasLocais; i++) {
      const regiao = esc(REGIOES);
      let pts;
      if (ruas && ruas.length) {
        pts = ruas[i];
      } else {
        const ang = ent(0, Math.PI);
        const perto = deslocar(ent(40, 260), ent(0, Math.PI * 2));
        const ini = deslocar(2200, ang, perto);
        const fim = deslocar(2200, ang + Math.PI, perto);
        const meio1 = deslocar(ent(-180, 180), ang + Math.PI / 2, perto);
        pts = [];
        for (let k = 0; k < 60; k++) {
          const t = k / 59;
          const a = (1 - t) * (1 - t);
          const b = 2 * (1 - t) * t;
          const c = t * t;
          pts.push([a * ini[0] + b * meio1[0] + c * fim[0], a * ini[1] + b * meio1[1] + c * fim[1]]);
        }
      }
      let codigo;
      do {
        codigo = `${regiao.id}${int(10, 99)}${esc(["0", "1", "2", "A", "C"])}-10`;
      } while (codigosUsados.has(codigo));
      codigosUsados.add(codigo);
      const prometido = esc([8, 10, 12, 15]);
      const baguna = i === 0 ? ent(0.8, 1.1) : ent(0.15, 0.7);
      const intervalos = [];
      for (let k = 0; k < 30; k++) {
        intervalos.push(Math.max(1, Math.round(prometido * (1 + (r() * 2 - 1) * baguna * 0.7 + (r() < baguna * 0.12 ? ent(0.6, 1.4) : 0)))));
      }
      locais.push({
        codigo,
        regiao: regiao.id,
        origem: esc(regiao.destinos),
        destino: esc(DESTINOS_CENTRO),
        prometido,
        minimo: Math.min(...intervalos),
        mediana: mediana(intervalos),
        maximo: Math.max(...intervalos),
        pontos: pts,
        local: true,
      });
    }

    // Ônibus nas linhas locais; a primeira tem dois andando juntos.
    const onibusLocais = [];
    let pref = 50000 + int(0, 900);
    locais.forEach((l, i) => {
      const qtd = int(3, 5);
      const vms = ent(3.5, 6.5);
      for (let k = 0; k < qtd; k++) {
        onibusLocais.push({ prefixo: String(pref++), linha: l.codigo, t: r(), sentido: r() < 0.5 ? 1 : -1, vms, local: true });
      }
      if (i === 0) {
        const grupo = onibusLocais.filter((o) => o.linha === l.codigo).slice(0, 2);
        grupo.forEach((o, j) => { o.t = 0.38 + j * 0.012; o.sentido = 1; o.comboio = true; });
        l.comboio = true;
      }
    });

    // Paradas sobre as linhas locais, perto do usuário.
    const paradas = [];
    locais.forEach((l, i) => {
      let melhor = 0;
      l.pontos.forEach((p, k) => {
        if (distancia(p, [lon, lat]) < distancia(l.pontos[melhor], [lon, lat])) melhor = k;
      });
      const ultimo = l.pontos.length - 1;
      // Segunda parada uns 300 m adiante na mesma linha.
      let adiante = melhor;
      while (adiante < ultimo && distancia(l.pontos[adiante], l.pontos[melhor]) < 300) adiante++;
      [melhor, adiante].slice(0, i < 2 ? 2 : 1).forEach((k) => {
        const coord = l.pontos[k];
        // Paradas a menos de 120 m de outra viram uma só.
        if (paradas.some((p) => distancia(p.coord, coord) < 120)) return;
        const passam = [l, ...locais.filter((o) => o !== l && r() < 0.35)];
        const chegadas = [];
        passam.forEach((linha) => {
          const primeira = int(1, 9);
          if (linha.comboio) {
            chegadas.push({ linha: linha.codigo, destino: linha.destino, nossa: primeira, oficial: primeira + int(-1, 4) });
            chegadas.push({ linha: linha.codigo, destino: linha.destino, nossa: primeira + 1, oficial: primeira + 1 + int(0, 5), junto: true });
            chegadas.push({ linha: linha.codigo, destino: linha.destino, nossa: primeira + int(22, 30), oficial: primeira + linha.prometido });
          } else {
            const segunda = primeira + linha.prometido + int(-4, 9);
            chegadas.push({ linha: linha.codigo, destino: linha.destino, nossa: primeira, oficial: Math.max(1, primeira + int(-2, 4)) });
            chegadas.push({ linha: linha.codigo, destino: linha.destino, nossa: segunda, oficial: primeira + linha.prometido });
          }
        });
        chegadas.sort((a, b) => a.nossa - b.nossa);
        paradas.push({ codigo: String(int(1000, 9999)), coord, distancia: Math.round(distancia(coord, [lon, lat])), chegadas });
      });
    });
    paradas.sort((a, b) => a.distancia - b.distancia);

    return { linhas: locais, onibus: onibusLocais, paradas, geradoEm: Date.now() };
  }

  window.DADOS_SIMULADOS = { REGIOES, linhas, onibus, comboios, regioes, pontos, gerarArredores };
})();
