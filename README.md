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
- [ ] Banco PostgreSQL + TimescaleDB + PostGIS (Docker)

Site (`web/`), primeira versão com **dados simulados**:

- [x] Parte da localização do usuário: paradas mais próximas e próximos ônibus
  (sem permissão ou fora de SP, mostra a região da Sé e explica o motivo)
- [x] Aviso quando dois ônibus da mesma linha chegam juntos e o próximo demora
- [x] Mapa ao vivo com cada ônibus na cor da sua região (a pintura da SPTrans)
- [x] "A cidade": linhas que mais fazem esperar, comboios e ranking por região
- [ ] Ligar na nossa API quando a coleta real começar

Para abrir o site localmente:

```powershell
python -m http.server 8765 --directory web
# depois abra http://127.0.0.1:8765
# para simular uma posição sem GPS: http://127.0.0.1:8765/?lat=-23.5614&lon=-46.6559
```

A localização é usada só no navegador: nenhuma coordenada é enviada a servidor.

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
cmd/coletor/            loop de coleta, configuração, sinais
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
