#!/usr/bin/env bash
set -euo pipefail

DB_NAME="${DB_NAME:-aform}"
DB_USER="${DB_USER:-aform}"
DB_PASS="${DB_PASS:-aform}"

APP_PRIVATE_CIDR="${APP_PRIVATE_CIDR:?APP_PRIVATE_CIDR must be set (IPv4/CIDR like 10.0.1.42/32) — env was not propagated from server.sh}"
if ! [[ "$APP_PRIVATE_CIDR" =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+(/[0-9]+)?$ ]]; then
  echo "ERROR: APP_PRIVATE_CIDR='$APP_PRIVATE_CIDR' is not a valid IPv4 or IPv4/CIDR" >&2
  exit 1
fi

REDIS_PASSWORD="${REDIS_PASSWORD:-change-me-redis-password}"

RMQ_USER="${RMQ_USER:-aform}"
RMQ_PASS="${RMQ_PASS:-change-me-rmq-password}"
RMQ_VHOST="${RMQ_VHOST:-/}"

DB_HOST="${DB_HOST:-$(hostname -I | awk '{print $1}')}"

echo "[private] Updating packages"
sudo apt update && sudo apt upgrade -y

echo "[private] Installing PostgreSQL, Redis, RabbitMQ"
sudo apt install -y postgresql redis-server rabbitmq-server

echo "[private] Enabling services"
sudo systemctl enable --now postgresql redis-server rabbitmq-server

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

echo "[private] Running SSL setup"
bash "${SCRIPT_DIR}/ssl_setup.sh"

for i in $(seq 1 30); do
  sudo -u postgres pg_isready -q && break
  [ "$i" = "30" ] && {
    echo "ERROR: PostgreSQL cluster not accepting connections after 30s" >&2
    sudo journalctl -u 'postgresql@*-main' --no-pager -n 50 >&2
    exit 1
  }
  sleep 1
done
for svc in redis-server rabbitmq-server; do
  if ! sudo systemctl is-active --quiet "$svc"; then
    echo "ERROR: $svc is not running. Aborting."
    exit 1
  fi
done

echo "[private] Creating/updating PostgreSQL role"
if sudo -u postgres bash -c "cd /tmp && psql -tc \"SELECT 1 FROM pg_roles WHERE rolname='${DB_USER}'\"" | grep -q 1; then
  sudo -u postgres bash -c "cd /tmp && psql -c \"ALTER USER ${DB_USER} WITH ENCRYPTED PASSWORD '${DB_PASS}';\""
else
  sudo -u postgres bash -c "cd /tmp && psql -c \"CREATE USER ${DB_USER} WITH ENCRYPTED PASSWORD '${DB_PASS}';\""
fi

sudo -u postgres bash -c "cd /tmp && psql -tc \"SELECT 1 FROM pg_database WHERE datname='${DB_NAME}'\"" | grep -q 1 \
  || sudo -u postgres bash -c "cd /tmp && psql -c \"CREATE DATABASE ${DB_NAME} OWNER ${DB_USER};\""

echo "[private] Granting schema ownership to ${DB_USER}"
sudo -u postgres bash -c "cd /tmp && psql -d ${DB_NAME} -c 'GRANT ALL PRIVILEGES ON ALL TABLES IN SCHEMA public TO ${DB_USER};'"
sudo -u postgres bash -c "cd /tmp && psql -d ${DB_NAME} -c 'GRANT ALL PRIVILEGES ON ALL SEQUENCES IN SCHEMA public TO ${DB_USER};'"
sudo -u postgres bash -c "cd /tmp && psql -d ${DB_NAME} -c 'ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT ALL ON TABLES TO ${DB_USER};'"
sudo -u postgres bash -c "cd /tmp && psql -d ${DB_NAME} -c 'ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT ALL ON SEQUENCES TO ${DB_USER};'"

PG_CONF="$(sudo find /etc/postgresql -type f -name postgresql.conf | head -n 1)"
PG_HBA="$(sudo find /etc/postgresql -type f -name pg_hba.conf | head -n 1)"

if [ -z "$PG_CONF" ] || [ -z "$PG_HBA" ]; then
  echo "ERROR: PostgreSQL config files not found."
  exit 1
fi

echo "[private] Configuring PostgreSQL listen + pg_hba for ${APP_PRIVATE_CIDR}"
sudo sed -i "s/^#\?listen_addresses.*/listen_addresses = '*'/" "$PG_CONF"

if ! sudo grep -q "${APP_PRIVATE_CIDR}.*scram-sha-256" "$PG_HBA"; then
  echo "hostssl    ${DB_NAME}    ${DB_USER}    ${APP_PRIVATE_CIDR}    scram-sha-256" \
    | sudo tee -a "$PG_HBA" >/dev/null
fi

echo "[private] Configuring Redis authentication + bind"
sudo sed -i "s/^#\?bind .*/bind group6-aform-staging.private.devopsinstitute.id/" /etc/redis/redis.conf
sudo sed -i "s/^#\?protected-mode .*/protected-mode yes/" /etc/redis/redis.conf
if sudo grep -q "^#\?requirepass" /etc/redis/redis.conf; then
  sudo sed -i "s/^#\?requirepass .*/requirepass ${REDIS_PASSWORD}/" /etc/redis/redis.conf
else
  echo "requirepass ${REDIS_PASSWORD}" | sudo tee -a /etc/redis/redis.conf >/dev/null
fi

echo "[private] Configuring RabbitMQ user/vhost"
sudo rabbitmqctl add_vhost "${RMQ_VHOST}" 2>/dev/null || true
sudo rabbitmqctl list_users | awk '{print $1}' | grep -qx "${RMQ_USER}" \
  || sudo rabbitmqctl add_user "${RMQ_USER}" "${RMQ_PASS}"
sudo rabbitmqctl set_permissions -p "${RMQ_VHOST}" "${RMQ_USER}" ".*" ".*" ".*"

echo "[private] Restarting services"
sudo systemctl restart postgresql redis-server rabbitmq-server

for i in $(seq 1 30); do
  sudo -u postgres pg_isready -q && break
  [ "$i" = "30" ] && {
    echo "ERROR: PostgreSQL cluster not accepting connections after restart" >&2
    sudo journalctl -u 'postgresql@*-main' --no-pager -n 50 >&2
    exit 1
  }
  sleep 1
done
for svc in redis-server rabbitmq-server; do
  if ! sudo systemctl is-active --quiet "$svc"; then
    echo "ERROR: $svc failed after restart."
    exit 1
  fi
done

if [ "${RMQ_VHOST}" = "/" ]; then
  RMQ_VHOST_URL="%2F"
else
  RMQ_VHOST_URL="${RMQ_VHOST}"
fi

echo "[private] Installing and Configuring Prometheus Exporters"

# RabbitMQ Exporter — built-in plugin
sudo rabbitmq-plugins enable rabbitmq_prometheus

# PostgreSQL Exporter
wget -qO- https://github.com/prometheus-community/postgres_exporter/releases/download/v0.15.0/postgres_exporter-0.15.0.linux-arm64.tar.gz | tar xvz
sudo mv postgres_exporter-0.15.0.linux-arm64/postgres_exporter /usr/local/bin/
rm -rf postgres_exporter-0.15.0.linux-arm64
sudo useradd --system --no-create-home --shell /bin/false postgres_exporter || true

sudo tee /etc/postgres_exporter.env > /dev/null <<EOF
DATA_SOURCE_NAME=postgresql://${DB_USER}:${DB_PASS}@localhost:5432/${DB_NAME}?sslmode=require&sslrootcert=/etc/ssl/aform/ca.crt
EOF
sudo chmod 600 /etc/postgres_exporter.env

sudo tee /etc/systemd/system/postgres_exporter.service > /dev/null <<EOF
[Unit]
Description=PostgreSQL Exporter
After=network.target postgresql.service

[Service]
User=root
EnvironmentFile=/etc/postgres_exporter.env
ExecStart=/usr/local/bin/postgres_exporter \
  --web.listen-address=127.0.0.1:9187 \
  --web.telemetry-path=/metrics
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
EOF

# Redis Exporter
wget -qO- https://github.com/oliver006/redis_exporter/releases/download/v1.62.0/redis_exporter-v1.62.0.linux-arm64.tar.gz | tar xvz
sudo mv redis_exporter-v1.62.0.linux-arm64/redis_exporter /usr/local/bin/
rm -rf redis_exporter-v1.62.0.linux-arm64
sudo useradd --system --no-create-home --shell /bin/false redis_exporter || true

sudo tee /etc/redis_exporter.env > /dev/null <<EOF
REDIS_PASSWORD=${REDIS_PASSWORD}
EOF
sudo chmod 600 /etc/redis_exporter.env

sudo tee /etc/systemd/system/redis_exporter.service > /dev/null <<EOF
[Unit]
Description=Redis Exporter
After=network.target

[Service]
User=root
EnvironmentFile=/etc/redis_exporter.env
ExecStart=/usr/local/bin/redis_exporter \
  --redis.addr=rediss://group6-aform-staging.private.devopsinstitute.id:6380 \
  --redis.password=$REDIS_PASSWORD \
  --skip-tls-verification \
  --web.listen-address=127.0.0.1:9121 \
  --web.telemetry-path=/metrics
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
EOF

sudo systemctl daemon-reload
sudo systemctl enable --now postgres_exporter redis_exporter

# Verify all exporters
for port in 9187 9121 15692; do
  if curl -sf "http://127.0.0.1:${port}/metrics" > /dev/null; then
    echo "[private] Exporter on port ${port} ✅"
  else
    echo "[private] WARNING: Exporter on port ${port} not responding ❌"
  fi
done

echo "[private] Done. Use these in the PUBLIC instance runtime:"
echo "DATABASE_URL=postgres://${DB_USER}:${DB_PASS}@${DB_HOST}:5432/${DB_NAME}?sslmode=verify-full&sslrootcert=/etc/ssl/aform-ca.crt"
echo "REDIS_URL=rediss://:${REDIS_PASSWORD}@${DB_HOST}:6380/0"
echo "RABBITMQ_URL=amqps://${RMQ_USER}:${RMQ_PASS}@${DB_HOST}:5671/%2F"

echo "[private] Configuring UFW for private instance"
PUBLIC_IP="${APP_PRIVATE_CIDR%/*}"  

sudo ufw --force reset
sudo ufw default deny incoming
sudo ufw default allow outgoing

sudo ufw allow from "$PUBLIC_IP" to any port 22 proto tcp comment "SSH from public"

sudo ufw allow from "$PUBLIC_IP" to any port 5432 proto tcp comment "PostgreSQL"

sudo ufw allow from "$PUBLIC_IP" to any port 6380 proto tcp comment "Redis TLS"

sudo ufw allow from "$PUBLIC_IP" to any port 5671 proto tcp comment "RabbitMQ TLS"

sudo ufw --force enable
sudo ufw status verbose

echo "[private] Cleaning up"
rm -f /tmp/private.env
rm -f /tmp/sshd_config
sudo find /var/lib/postgresql -type f \( \
  -name "*.dump" \
  -o -name "dump.sql" \
  -o -name "*.sql.bak" \
  -o -name "*.bak" \
  -o -name "*.old" \
  -o -name "*.tmp" \
\) -delete 2>/dev/null || true
sudo find /home/ubuntu -type f \( \
  -name "*.dump" \
  -o -name "dump.sql" \
  -o -name "*.sql.bak" \
\) -delete 2>/dev/null || true
history -c

rm -f "${SCRIPT_DIR}/db.sh"
rm -f "${SCRIPT_DIR}/ssl_setup.sh"
rmdir "${SCRIPT_DIR}" 2>/dev/null || true