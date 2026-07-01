#!/usr/bin/env bash
set -euo pipefail

DB_NAME="${DB_NAME:-aform}"
DB_USER="${DB_USER:-aform}"
DB_PASS="${DB_PASS:-aform}"

APP_PRIVATE_CIDR="${APP_PRIVATE_CIDR:-group6-aform-prod-psql.private.devopsinstitute.id/32}"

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

for svc in postgresql redis-server rabbitmq-server; do
  if ! sudo systemctl is-active --quiet "$svc"; then
    echo "ERROR: $svc is not running. Aborting."
    exit 1
  fi
done

echo "[private] Creating PostgreSQL role/db if missing"
sudo -u postgres bash -c "cd /tmp && psql -tc \"SELECT 1 FROM pg_roles WHERE rolname='${DB_USER}'\"" | grep -q 1 \
  || sudo -u postgres bash -c "cd /tmp && psql -c \"CREATE USER ${DB_USER} WITH ENCRYPTED PASSWORD '${DB_PASS}';\""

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
sudo sed -i "s/^#\?bind .*/bind group6-aform-prod-redis.private.devopsinstitute.id/" /etc/redis/redis.conf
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

for svc in postgresql redis-server rabbitmq-server; do
  if ! sudo systemctl is-active --quiet "$svc"; then
    echo "ERROR: $svc failed after restart."
    exit 1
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
