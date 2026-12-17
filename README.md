# Observatório do Ônibus SP

Coleta em tempo real a posição da frota de ônibus de São Paulo (API Olho Vivo
da SPTrans) para medir o que nenhum app mostra: linhas mais irregulares,
ônibus andando em comboio, velocidade dentro e fora dos corredores e erro da
previsão oficial de chegada.

## Status

Módulo 1 (coleta), em andamento:

- [x] Login na API Olho Vivo com sessão por cookie e relogin automático no 401
- [x] Coleta periódica de `/Posicao` (frota inteira)
- [x] Armazenamento bruto em disco (`dados/raw/AAAA-MM-DD/HHMMSS.json.gz`, UTC)
- [x] Retentativa com backoff exponencial para falhas passageiras
- [x] Encerramento limpo com Ctrl+C
- [x] API HTTP com posições, paradas, previsão e comboios (`cmd/servidor`)
- [ ] Banco PostgreSQL + TimescaleDB + PostGIS (Docker)

Site (`web/`). Só mostra dado real da SPTrans; o que não existe não aparece:

- [x] Parte da localização do usuário (sem permissão ou fora de SP, mostra a
  região da Sé e explica o motivo)
- [x] Mapa com a posição de cada ônibus, atualizada a cada 10 s (o servidor avisa o site)
- [x] Paradas perto de você com a previsão de chegada da SPTrans, e aviso
  quando dois ônibus da mesma linha vêm juntos
- [x] Linhas rodando perto agora; tela da linha com os ônibus dela no mapa
- [x] "A cidade": frota rodando agora e ônibus andando grudados (comboios)
- [x] "Para onde vamos": busca o lugar, calcula a rota de ônibus, metrô e trem
  com a tabela oficial (GTFS) e uma IA (Gemini) explica a rota em texto
- [x] Todas as paradas de ônibus da cidade e o trajeto de cada linha (GTFS)
- [ ] Rankings de espera e nossa própria previsão (dependem do histórico no banco)

A localização só vai para o nosso servidor como área do mapa (para buscar os
ônibus e as paradas dali) e como ponto de partida de uma rota; o servidor não
guarda nada disso. Para a IA vão só nomes de linhas e paradas e horários,
nunca coordenadas.
Sem conexão com a API, o mapa fica sem ônibus e a tela avisa.

## Rodando o site com dados reais

`cmd/servidor` faz a coleta e serve o site e a API no mesmo processo:

```powershell
go run ./cmd/servidor
# abra http://127.0.0.1:8080
# para simular uma posição sem GPS: http://127.0.0.1:8080/?lat=-23.5614&lon=-46.6559
```

| Rota | O que devolve |
|------|---------------|
| `GET /api/posicoes` | todos os ônibus da última coleta |
| `GET /api/posicoes?bbox=oeste,sul,leste,norte` | só os ônibus dentro do retângulo |
| `GET /api/posicoes?linha=id` | só os ônibus de uma linha num sentido |
| `GET /api/posicoes?trecho=letreiro\|destino` | só os ônibus das linhas de uma rota, no sentido dela (repita `trecho`; vazio = nenhum) |
| `GET /api/paradas?bbox=oeste,sul,leste,norte` | todas as paradas de ônibus da área, pelo GTFS (até ~10 km de lado); sem GTFS, só as que a SPTrans informa (~5 km) |
| `GET /api/trajeto?linha=letreiro&destino=nome` | caminho oficial da linha nesse sentido e as paradas dele, em ordem |
| `GET /api/previsao?parada=codigo` | previsão de chegada da SPTrans, com os minutos calculados |
| `GET /api/comboios` | grupos de ônibus da mesma linha andando grudados agora |
| `GET /api/saude` | hora e idade da última coleta (503 se velha) |
| `GET /api/eventos` | aviso (Server-Sent Events) a cada coleta nova, com o horário dela |
| `GET /api/viagem/estado` | se as rotas (GTFS), a busca de lugares e a IA estão prontas |
| `GET /api/lugares?q=texto` | lugares na Grande São Paulo com esse nome ou endereço |
| `GET /api/rota?de=lat,lon&para=lat,lon` | opções de viagem saindo agora, pela tabela oficial |
| `POST /api/rota/explicar` | texto da IA explicando uma opção (`{destino, opcao}`) |

Cada ônibus vai como lista na ordem de `campos`
(`prefixo, linha, id_linha, sentido, destino, lat, lon, horario, acessivel, parado_desde`),
o que deixa a resposta menor que um objeto por ônibus. `parado_desde` é o
horário (segundos desde 1970) em que o ônibus parou, se ele não sai de um raio
de 100 m há 10 min ou mais; senão, 0. `parados_cidade` conta esses ônibus na
cidade inteira. `referencia_gps` é o "agora" da coleta medido pelo próprio GPS
(90% dos ônibus têm horário até ele); ônibus com GPS mais de 3 min mais velho
que isso não vão na resposta.

Paradas ficam guardadas 12 h e previsões 20 s no servidor, e pedidos iguais
ao mesmo tempo viram uma chamada só à SPTrans.

| Variável            | Padrão           | Descrição                        |
|---------------------|------------------|----------------------------------|
| `SERVIDOR_ENDERECO` | `127.0.0.1:8080` | onde o servidor escuta           |
| `AO_VIVO_INTERVALO` | `10s`            | de quanto em quanto tempo o mapa recebe posições novas (em disco continua `COLETOR_INTERVALO`) |
| `SITE_DIR`          | `web`            | pasta dos arquivos do site       |
| `GTFS_ARQUIVO`      | `dados/gtfs/gtfs.zip` | linhas e horários oficiais (GTFS) |
| `GEMINI_API_KEY`    | (opcional)       | chave da IA; sem ela, rotas sem explicação |
| `GEMINI_MODELO`     | o Flash estável mais novo | modelo do Gemini            |
| `NOMINATIM_URL`     | Nominatim público | serviço de busca de lugares     |
| `LUGARES_USER_AGENT`| `transit-route-planner/0.1` | identificação nos pedidos ao Nominatim |

### Aba "Para onde vamos"

Precisa de dois passos manuais:

1. **GTFS da SPTrans.** Baixe o arquivo GTFS no portal de desenvolvedores da
   SPTrans (pede login) e salve como `dados\gtfs\gtfs.zip`. Sem ele, a aba
   busca o lugar mas avisa que a rota ainda não sai.
2. **Chave do Gemini (grátis).** Crie em aistudio.google.com e rode
   `setx GEMINI_API_KEY "sua-chave"` (reabra o terminal). Sem ela, a rota
   aparece sem o botão "Explicar com IA".

As variáveis do coletor (abaixo) também valem aqui.

## Rodando o coletor

Pré-requisitos: Go 1.27+ e uma chave da API Olho Vivo
(portal de desenvolvedores da SPTrans).

```powershell
setx SPTRANS_TOKEN "sua-chave"   # reabra o terminal depois
go run ./cmd/coletor
```

| Variável            | Padrão           | Descrição                        |
|---------------------|------------------|----------------------------------|
| `SPTRANS_TOKEN`     | (obrigatória)    | chave do aplicativo na SPTrans   |
| `COLETOR_INTERVALO` | `30s`            | intervalo entre coletas          |
| `COLETOR_DIR`       | `%LOCALAPPDATA%\atrasabus` | pasta dos snapshots (fora do projeto) |
| `COLETOR_DIAS`      | `30`             | dias de snapshots guardados; os mais antigos são apagados (0 = nunca) |
| `OLHOVIVO_URL`      | API v2.1 oficial | endereço da API                  |

Testes (usam um servidor falso, não precisam de chave):

```powershell
go test ./...
```

## Publicando numa máquina Linux

Numa máquina Ubuntu (ARM ou x86, 1 GB de memória basta: o servidor usa ~220 MB),
com acesso por SSH e o GTFS já em `dados\gtfs\gtfs.zip`:

```powershell
powershell -ExecutionPolicy Bypass -File implantar\enviar.ps1 -Maquina IP -Chave C:\caminho\chave.key
```

O script compila, envia e instala como serviço (liga junto com a máquina e
volta sozinho se cair). O https sai pelo Tailscale Funnel; na primeira vez ele
mostra um link para entrar na conta. O mesmo comando publica versões novas.
As chaves saem das variáveis de ambiente e ficam em `/etc/atrasabus/env`, que só o
root lê. Nenhuma porta precisa ser aberta além da do SSH.

## Estrutura

```
cmd/coletor/            só coleta, sem servir nada
cmd/servidor/           coleta + API + site num processo só
internal/coleta/        loop de coleta compartilhado pelos dois comandos
internal/config/        leitura das variáveis de ambiente
internal/api/           rotas /api/*: posições, paradas, previsão, comboios, viagem, saúde
internal/gtfs/          leitura do GTFS (paradas, linhas, viagens, frequências, formas)
internal/rota/          planejador de rotas (RAPTOR) sobre o GTFS
internal/lugares/       busca de lugares no Nominatim (OpenStreetMap)
internal/ia/            cliente do Gemini e conferência do texto da IA
internal/olhovivo/      cliente HTTP da API e tipos do JSON
internal/armazenamento/ gravação atômica e leitura dos snapshots brutos
internal/retry/         retentativa com backoff exponencial
implantar/              scripts para publicar numa máquina Linux
web/                    site estático (HTML, CSS, JS)
```

## Decisões

- **Guardar o JSON bruto antes de qualquer processamento.** Se o modelo do
  banco mudar ou um bug de parsing aparecer, dá para reprocessar o histórico.
  A API só informa o "agora"; o que não foi guardado se perde.
- **Snapshots fora da pasta do projeto e só os últimos 30 dias.** São ~490 MB
  por dia, grandes demais para ficar junto do código. Por isso ficam em
  `%LOCALAPPDATA%\atrasabus` (no Linux, `~/.cache/atrasabus`; num
  servidor, defina `COLETOR_DIR`). A cada 6 h o coletor apaga os dias com
  mais de `COLETOR_DIAS` dias (~15 GB no máximo com 30); só mexe em pastas
  com nome de data dentro de `raw`.
- **Escrita atômica (arquivo `.tmp` + rename).** Um processo morto no meio da
  escrita nunca deixa um snapshot corrompido.
- **Token só por variável de ambiente.** Erros de rede têm o token removido da
  URL antes de ir para o log.
- **Falha numa rodada não derruba o coletor.** Só token recusado na partida é
  fatal, porque é erro de configuração e insistir não resolve.
- **Mapa a cada 10 s, disco a cada 30 s.** Medido nos dados reais: cada
  ônibus manda posição a cada ~45 s, mas cada um num horário, então a cada
  10 s chega posição nova de uns 20% da frota. Para o arquivo, 30 s já não
  perde nenhuma posição; para o mapa, esperar 30 s deixava o ônibus até 30 s
  mais atrasado do que a SPTrans já entrega. Por isso o servidor busca a cada
  10 s e só guarda em disco a cada 30 s.
- **O servidor avisa o site, em vez de o site perguntar.** `/api/eventos`
  (Server-Sent Events) manda um aviso a cada coleta nova e o site busca as
  posições na hora. Perguntando a cada 15 s, a posição podia chegar 15 s
  depois de pronta. Se o aviso cair, o site volta a perguntar a cada 15 s.
- **Ônibus parado fica no mapa, mas em cinza e fora do "rodando".** Ônibus
  no ponto final ou recolhido continua mandando GPS, então a SPTrans o
  informa como se estivesse na linha. Quem não sai de um raio de 100 m há
  10 min ou mais aparece em cinza, com "parado há pelo menos N min", e não
  entra nas contagens de ônibus rodando. Ele está mesmo ali, então não some;
  só não é tratado como um ônibus que vai passar. A conta é feita contra o
  ponto onde ele parou, não contra a posição anterior: assim um ônibus
  andando devagar no trânsito não vira "parado" aos poucos.
- **Nada de "adivinhar" para onde o ônibus foi.** Entre uma posição e outra o
  ônibus fica parado no mapa: mover pelo trajeto seria mostrar um lugar onde
  ele talvez não esteja.
- **Posição velha sai do mapa.** A SPTrans continua mandando a última posição
  de ônibus cujo GPS parou, às vezes de horas atrás. O servidor compara cada
  ônibus com o GPS da própria coleta (não com o relógio do servidor, que pode
  estar errado) e tira quem está mais de 3 min atrás. No site, o ônibus vai
  ficando mais claro a partir de 1 min sem posição nova e some aos 3 min.
- **O site desconfia do próprio dado.** A idade de cada posição é contada com
  o relógio do servidor, não o do celular. Se a última coleta tem mais de
  45 s, aparece um aviso no topo; com mais de 90 s, todos os ônibus saem do
  mapa e as listas dizem que não há posição nova. Se o servidor cai, o aviso
  diz isso. Quando a SPTrans volta, os ônibus voltam sozinhos.
- **Ao reiniciar, o servidor relê os últimos 15 min do disco.** Sem isso, todo
  ônibus parado no terminal pareceria rodando por 10 min depois de cada
  reinício. Só entra o trecho contínuo mais recente (sem buracos de mais de
  2 min) e nada disso é servido como posição atual: o mapa só aparece com a
  primeira coleta ao vivo. Por isso "parado há pelo menos N min" vai no máximo
  a 15 min logo depois de um reinício.
- **Rota não envelhece calada.** A rota mostra a hora em que foi calculada. Se
  o horário de embarque já passou, aparece um aviso com o botão "refaça a
  rota agora". A previsão ao vivo do primeiro ônibus é buscada de novo a cada
  20 s e some se a SPTrans parar de informar a linha.
- **Coleta e API no mesmo processo, por enquanto.** Sem banco nem Redis ainda,
  a última coleta fica em memória e a API lê dela direto. Quando o banco
  existir, os dois se separam.
- **Comboio só com critério conservador.** Mesma linha e sentido, a menos de
  300 m, perto também na posição anterior, e os dois rodando (300 m ou mais
  em 2 a 5 minutos). A SPTrans encaixa as posições em pontos fixos do
  trajeto, então dois ônibus no mesmo ponto uma vez pode ser coincidência; e
  ônibus manobrando no terminal não são comboio.
- **Paradas e trajetos pelo GTFS.** A SPTrans só devolve parte das paradas de
  cada linha (a 875A vinha com 6; no GTFS, um sentido dela tem 78). Com o
  GTFS carregado, o site mostra todas as paradas de ônibus, e a previsão
  continua vindo da SPTrans. Sem GTFS, o servidor volta ao jeito antigo: pega
  as linhas com ônibus na área e pede as paradas de cada uma.
- **Trajeto sem chutar o sentido.** O trajeto é achado pelo destino que a
  SPTrans informa. Em 2.100 linhas ao vivo, o nome bateu com o do GTFS em 90%;
  as outras só tinham um sentido no GTFS, então é ele. Se houver dois e o nome
  não bater, o trajeto não aparece.
- **A rota é calculada por nós, a IA só explica.** IA sozinha inventa linhas.
  O servidor calcula a rota com a tabela oficial (algoritmo RAPTOR: até 4
  conduções, até 1 km a pé na ponta, até 400 m de baldeação a pé) e manda
  para o Gemini só os passos. Se o texto citar uma linha que não está na rota,
  o servidor joga o texto fora e mostra um erro.
- **Na aba da rota, só os ônibus da rota.** Com a frota inteira o mapa
  virava um mar de pontos. Ali aparecem só a rota e os ônibus das linhas
  dela indo para o mesmo lado; os pontos de parada saem. O sentido é
  conferido pelos dois terminais que a SPTrans informa para a linha (o
  destino do GTFS bate com eles em 90% das linhas); quando não bate (linha
  circular, nome diferente), aparece a linha toda, sem chutar o sentido.
- **Além da rota mais rápida, o caminho de sempre.** O RAPTOR só devolve a
  mais rápida para cada número de conduções, então "Linha 1 até a Sé e
  Linha 3" sumia quando "Linha 1 até a Luz e Linha 11" chegava antes. Agora
  o planejador calcula de novo tirando cada linha da rota mais rápida (uma
  por vez, até 4) e mostra até 2 caminhos com outras linhas, sem mais
  conduções e sem passar de 1,5 vez o tempo da mais rápida + 10 min.
- **IA com reserva e sem texto pela metade.** O servidor pede pouco
  raciocínio ao Gemini (o padrão gastava o limite de tokens e cortava o
  texto no meio). Se o modelo mais novo estiver sobrecarregado, tenta o
  próximo na hora; se só estiver lento, depois de 6 s o próximo começa junto
  e vale a primeira resposta. Texto cortado nunca aparece.
- **Busca de lugares com respeito ao Nominatim.** No máximo 1 pedido por
  segundo, resultados guardados por 24 h e busca limitada à Grande São Paulo.
- **Erro de digitação corrigido aqui mesmo.** O Nominatim não acha
  "Parque Ibiapuera". Quando a busca volta vazia, o servidor troca cada
  palavra desconhecida pela mais parecida entre as ~13 mil palavras dos nomes
  de paradas, linhas e destinos do GTFS (1 letra de diferença; 2 em palavras
  de 8 letras ou mais; palavras de menos de 4 letras ficam como estão), busca
  de novo e o site mostra "Mostrando resultados para …". Sem nada parecido,
  não inventa: continua "não achamos".
- **Resposta completa comprimida uma vez por coleta.** Cerca de 7.600 ônibus
  viram 640 KB de JSON, ou 135 KB em gzip, servidos em ~3 ms. Com `bbox` (o
  site pede só a área da tela) a região da Paulista dá ~5,6 KB.

## Números medidos

| O quê                                    | Valor           |
|------------------------------------------|-----------------|
| Ônibus em circulação (dia útil, tarde)   | ~7.600          |
| Linhas com ônibus rodando                | ~1.990          |
| Snapshot bruto de `/Posicao`             | ~1 MB, 170 KB gz |
| Disco por dia, coletando a cada 30 s     | ~490 MB (30 dias: ~15 GB) |
| Intervalo típico entre posições de um ônibus | ~40 s       |
| Posições num ponto que outro ônibus também usa (1 h) | 73%     |
| GTFS da SPTrans (dez/2026)               | 22.256 paradas, 1.367 linhas (9 de metrô, 7 da CPTM) |
| Carregar o GTFS ao ligar o servidor      | 2,4 s, ~163 MB de memória |
| Calcular uma rota                        | 2 a 17 ms (com alternativas, 30 a 300 ms) |
| Idade da posição quando a SPTrans entrega | mediana 23 s, 90% até 42 s |
| Ônibus com posição nova a cada 10 s      | ~20%            |
| Ônibus no mesmo lugar (100 m) há 10+ min, dia útil 16h | 14% (4,5% há mais de 1 h) |
| Aviso de coleta nova chegando ao site    | 1 a 2 s depois do início da coleta |
| Abrir o site até pedir os ônibus (cache cheio) | 0,4 s (antes 3,2 s) |
| Ônibus com GPS mais de 5 min atrás na resposta da SPTrans | ~14 (o pior, 3 h) |
| Reler 15 min do disco ao reiniciar       | 29 snapshots em 0,85 s |
| Explicação da IA (Gemini com alta demanda, dez/2026) | ~21 s; 2 de 3 dentro do limite de 28 s |

`lt0` e `lt1` de `/Posicao` não trocam com o sentido: `lt0` é sempre o terminal
principal e `lt1` o secundário. Olhando para que lado os ônibus andam, o
sentido 1 vai para `lt0` e o sentido 2 para `lt1` (conferido em 875A, 6200,
6403, 8000 e 8705).

O `stop_id` do GTFS é o mesmo código de parada (`cp`) do Olho Vivo. Por isso a
rota pode mostrar a previsão ao vivo do primeiro ônibus sem tabela de conversão.
