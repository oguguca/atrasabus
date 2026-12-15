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
- [x] Mapa com a posição de cada ônibus, atualizada a cada 15 s
- [x] Paradas perto de você com a previsão de chegada da SPTrans, e aviso
  quando dois ônibus da mesma linha vêm juntos
- [x] Linhas rodando perto agora; tela da linha com os ônibus dela no mapa
- [x] "A cidade": frota rodando agora e ônibus andando grudados (comboios)
- [ ] Todas as paradas e trajetos das linhas (dependem do GTFS)
- [ ] Rankings de espera e nossa própria previsão (dependem do histórico no banco)

A localização fica no navegador. Só a área do mapa vai para o nosso servidor,
para buscar os ônibus e as paradas dali; o servidor não guarda nada disso.
Sem conexão com a API, o mapa fica sem ônibus e a tela avisa.

## Rodando o site com dados reais

`cmd/servidor` faz a coleta e serve o site e a API no mesmo processo:

```powershell
go run ./cmd/servidor
# abra http://127.0.0.1:8080
# para simular uma posição sem GPS: http://127.0.0.1:8080/?lat=-23.5614&lon=-46.6559
```

| Rota                                        | O que devolve                                   |
|---------------------------------------------|-------------------------------------------------|
| Rota | O que devolve |
|------|---------------|
| `GET /api/posicoes` | todos os ônibus da última coleta |
| `GET /api/posicoes?bbox=oeste,sul,leste,norte` | só os ônibus dentro do retângulo |
| `GET /api/posicoes?linha=id` | só os ônibus de uma linha num sentido |
| `GET /api/paradas?bbox=oeste,sul,leste,norte` | paradas que a SPTrans informa na área (até ~5 km de lado) |
| `GET /api/previsao?parada=codigo` | previsão de chegada da SPTrans, com os minutos calculados |
| `GET /api/comboios` | grupos de ônibus da mesma linha andando grudados agora |
| `GET /api/saude` | hora e idade da última coleta (503 se velha) |

Cada ônibus vai como lista na ordem de `campos`
(`prefixo, linha, id_linha, sentido, destino, lat, lon, horario, acessivel`),
o que deixa a resposta menor que um objeto por ônibus.

Paradas ficam guardadas 12 h e previsões 20 s no servidor, e pedidos iguais
ao mesmo tempo viram uma chamada só à SPTrans.

| Variável            | Padrão           | Descrição                        |
|---------------------|------------------|----------------------------------|
| `SERVIDOR_ENDERECO` | `127.0.0.1:8080` | onde o servidor escuta           |
| `SITE_DIR`          | `web`            | pasta dos arquivos do site       |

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
| `COLETOR_DIR`       | `dados`          | pasta dos snapshots              |
| `OLHOVIVO_URL`      | API v2.1 oficial | endereço da API                  |

Testes (usam um servidor falso, não precisam de chave):

```powershell
go test ./...
```

## Estrutura

```
cmd/coletor/            só coleta, sem servir nada
cmd/servidor/           coleta + API + site num processo só
internal/coleta/        loop de coleta compartilhado pelos dois comandos
internal/config/        leitura das variáveis de ambiente
internal/api/           rotas /api/*: posições, paradas, previsão, comboios, saúde
internal/olhovivo/      cliente HTTP da API e tipos do JSON
internal/armazenamento/ gravação atômica dos snapshots brutos
internal/retry/         retentativa com backoff exponencial
web/                    site estático (HTML, CSS, JS, dados simulados)
```

## Decisões

- **Guardar o JSON bruto antes de qualquer processamento.** Se o modelo do
  banco mudar ou um bug de parsing aparecer, dá para reprocessar o histórico.
  A API só informa o "agora"; o que não foi guardado se perde.
- **Escrita atômica (arquivo `.tmp` + rename).** Um processo morto no meio da
  escrita nunca deixa um snapshot corrompido.
- **Token só por variável de ambiente.** Erros de rede têm o token removido da
  URL antes de ir para o log.
- **Falha numa rodada não derruba o coletor.** Só token recusado na partida é
  fatal, porque é erro de configuração e insistir não resolve.
- **Coleta a cada 30 s.** Medido nos dados reais: cada ônibus manda posição
  mais ou menos a cada 40 s, então 30 s não perde nenhuma. Coletar mais
  rápido só repetiria dados.
- **Coleta e API no mesmo processo, por enquanto.** Sem banco nem Redis ainda,
  a última coleta fica em memória e a API lê dela direto. Quando o banco
  existir, os dois se separam.
- **Comboio só com critério conservador.** Mesma linha e sentido, a menos de
  300 m, perto também na posição anterior, e os dois rodando (300 m ou mais
  em 2 a 5 minutos). A SPTrans encaixa as posições em pontos fixos do
  trajeto, então dois ônibus no mesmo ponto uma vez pode ser coincidência; e
  ônibus manobrando no terminal não são comboio.
- **Paradas pela própria SPTrans.** A API não busca paradas por lugar: o
  servidor pega as linhas com ônibus na área e pede as paradas de cada uma.
  A SPTrans só devolve parte das paradas de cada linha (a 875A, por exemplo,
  vem com 6), então algumas paradas reais não aparecem até entrar o GTFS.
- **Resposta completa comprimida uma vez por coleta.** Cerca de 7.600 ônibus
  viram 640 KB de JSON, ou 135 KB em gzip, servidos em ~3 ms. Com `bbox` (o
  site pede só a área da tela) a região da Paulista dá ~5,6 KB.

## Números medidos

| O quê                                    | Valor           |
|------------------------------------------|-----------------|
| Ônibus em circulação (dia útil, tarde)   | ~7.600          |
| Linhas com ônibus rodando                | ~1.990          |
| Snapshot bruto de `/Posicao`             | ~1 MB, 170 KB gz |
| Disco por dia, coletando a cada 30 s     | ~490 MB         |
| Intervalo típico entre posições de um ônibus | ~40 s       |
| Posições num ponto que outro ônibus também usa (1 h) | 73%     |

`lt0` e `lt1` de `/Posicao` não trocam com o sentido: `lt0` é sempre o terminal
principal e `lt1` o secundário. Olhando para que lado os ônibus andam, o
sentido 1 vai para `lt0` e o sentido 2 para `lt1` (conferido em 875A, 6200,
6403, 8000 e 8705).
