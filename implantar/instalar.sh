#!/bin/bash
# Instala ou atualiza o servidor numa máquina Ubuntu. Quem chama é o
# enviar.ps1, que já deixou os arquivos na mesma pasta deste script e manda
# as chaves pela entrada padrão. Pode rodar de novo quantas vezes quiser.
set -euo pipefail

origem=$(cd "$(dirname "$0")" && pwd)
destino=/opt/atrasabus

# As chaves vêm pela entrada padrão para não aparecerem na lista de processos.
chaves=$(tr -d '\r')
exec </dev/null
if ! grep -q '^SPTRANS_TOKEN=.' <<<"$chaves"; then
  echo "Faltou a SPTRANS_TOKEN." >&2
  exit 1
fi

echo "== Usuario e pastas"
id atrasabus &>/dev/null || useradd --system --home-dir /var/lib/atrasabus --shell /usr/sbin/nologin atrasabus
install -d -m 755 "$destino"
install -d -m 750 -o atrasabus -g atrasabus /var/lib/atrasabus
install -d -m 700 /etc/atrasabus
(umask 077; printf '%s\n' "$chaves" > /etc/atrasabus/env)

# Folga para a máquina de 1 GB não ficar sem memória durante uma atualização.
if [ ! -e /swapfile ]; then
  echo "== Memoria de reserva (1 GB em disco)"
  fallocate -l 1G /swapfile
  chmod 600 /swapfile
  mkswap /swapfile >/dev/null
  swapon /swapfile
  echo '/swapfile none swap sw 0 0' >> /etc/fstab
fi

echo "== Programa, site e GTFS"
# Copia ao lado e troca no fim: o servidor em uso nunca vê arquivo pela metade.
install -m 755 "$origem/servidor" "$destino/servidor.novo"
mv "$destino/servidor.novo" "$destino/servidor"
install -m 644 "$origem/gtfs.zip" "$destino/gtfs.zip.novo"
mv "$destino/gtfs.zip.novo" "$destino/gtfs.zip"
rm -rf "$destino/web.novo"
cp -r "$origem/web" "$destino/web.novo"
chmod -R u=rwX,go=rX "$destino/web.novo"
rm -rf "$destino/web"
mv "$destino/web.novo" "$destino/web"

echo "== Servico"
cat > /etc/systemd/system/atrasabus.service <<'UNIDADE'
[Unit]
Description=Observatorio do Onibus SP
Wants=network-online.target
After=network-online.target
StartLimitIntervalSec=0

[Service]
User=atrasabus
WorkingDirectory=/opt/atrasabus
EnvironmentFile=/etc/atrasabus/env
Environment=TZ=America/Sao_Paulo
Environment=SERVIDOR_ENDERECO=127.0.0.1:8080
Environment=SITE_DIR=/opt/atrasabus/web
Environment=GTFS_ARQUIVO=/opt/atrasabus/gtfs.zip
Environment=COLETOR_DIR=/var/lib/atrasabus
ExecStart=/opt/atrasabus/servidor
Restart=always
RestartSec=10
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
ReadWritePaths=/var/lib/atrasabus

[Install]
WantedBy=multi-user.target
UNIDADE
systemctl daemon-reload
systemctl enable atrasabus
systemctl restart atrasabus

echo "== Esperando a primeira coleta"
pronto=
for _ in $(seq 30); do
  if curl -fsS -m 3 http://127.0.0.1:8080/api/saude 2>/dev/null; then
    pronto=sim
    echo
    break
  fi
  sleep 2
done
if [ -z "$pronto" ]; then
  echo "O servidor nao fez nenhuma coleta em 1 minuto. Ultimas mensagens:" >&2
  journalctl -u atrasabus -n 20 --no-pager >&2
  exit 1
fi

echo "== Endereco https (Tailscale)"
if ! command -v tailscale >/dev/null; then
  curl -fsSL https://tailscale.com/install.sh | sh
fi
if ! tailscale status &>/dev/null; then
  echo "Abra no navegador o link que aparecer abaixo e entre na sua conta:"
  tailscale up --hostname=onibus-sp
fi
echo "Se aparecer um link para ligar o Funnel, abra e confirme:"
tailscale funnel --bg 8080
tailscale funnel status
