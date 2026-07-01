#!/usr/bin/env bash
set -euo pipefail

SSL_DIR="/etc/ssl/aform"
CA_KEY="$SSL_DIR/ca.key"
CA_CERT="$SSL_DIR/ca.crt"
SERVER_KEY="$SSL_DIR/server.key"
SERVER_CERT="$SSL_DIR/server.crt"
SERVER_CSR="$SSL_DIR/server.csr"

DAYS=3650
PRIVATE_HOST_IP="${PRIVATE_HOST_IP:-$(hostname -I | awk '{print $1}')}"
PRIVATE_HOSTNAME="${PRIVATE_HOSTNAME:-group6-aform-prod-psql.private.devopsinstitute.id}"

echo "[ssl] Creating SSL directory"
sudo mkdir -p "$SSL_DIR"

# ── Generate CA ─────────────────────────────────────────────────────────────
echo "[ssl] Generating CA"
sudo openssl genrsa -out "$CA_KEY" 4096
sudo openssl req -new -x509 -days "$DAYS" \
  -key "$CA_KEY" -out "$CA_CERT" \
  -subj "/CN=aform-private-ca/O=aform/C=ID"

# ── Generate server key + cert signed by CA ──────────────────────────────────
echo "[ssl] Generating server certificate"
sudo openssl genrsa -out "$SERVER_KEY" 4096
sudo openssl req -new -key "$SERVER_KEY" -out "$SERVER_CSR" \
  -subj "/CN=${PRIVATE_HOSTNAME}/O=aform/C=ID"

EXT_FILE="$(mktemp)"
printf "subjectAltName=IP:%s,DNS:%s,DNS:group6-aform-prod-redis.private.devopsinstitute.id,DNS:group6-aform-prod-rmq.private.devopsinstitute.id\n" \
  "$PRIVATE_HOST_IP" "$PRIVATE_HOSTNAME" > "$EXT_FILE"

sudo openssl x509 -req -days "$DAYS" \
  -in "$SERVER_CSR" \
  -CA "$CA_CERT" -CAkey "$CA_KEY" -CAcreateserial \
  -out "$SERVER_CERT" \
  -extfile "$EXT_FILE"

rm -f "$EXT_FILE"
sudo chmod 600 "$CA_KEY" "$SERVER_KEY"
sudo chmod 644 "$CA_CERT" "$SERVER_CERT"

# ── PostgreSQL ───────────────────────────────────────────────────────────────
echo "[ssl] Configuring PostgreSQL SSL"
PG_CONF="$(sudo find /etc/postgresql -name postgresql.conf | head -n1)"
PG_HBA="$(sudo find /etc/postgresql -name pg_hba.conf | head -n1)"

# Data dir is different from config dir — use absolute paths to avoid confusion
PG_SSL_DIR="/etc/ssl/aform/pg"
sudo mkdir -p "$PG_SSL_DIR"

sudo cp "$SERVER_CERT" "$PG_SSL_DIR/server.crt"
sudo cp "$SERVER_KEY"  "$PG_SSL_DIR/server.key"
sudo cp "$CA_CERT"     "$PG_SSL_DIR/ca.crt"

sudo chown postgres:postgres \
  "$PG_SSL_DIR/server.crt" \
  "$PG_SSL_DIR/server.key" \
  "$PG_SSL_DIR/ca.crt"
sudo chmod 600 "$PG_SSL_DIR/server.key"
sudo chmod 644 "$PG_SSL_DIR/server.crt" "$PG_SSL_DIR/ca.crt"

# Use absolute paths so PostgreSQL finds them regardless of data dir location
sudo sed -i "s|^#\?ssl\s*=.*|ssl = on|"                                         "$PG_CONF"
sudo sed -i "s|^#\?ssl_cert_file.*|ssl_cert_file = '$PG_SSL_DIR/server.crt'|"   "$PG_CONF"
sudo sed -i "s|^#\?ssl_key_file.*|ssl_key_file = '$PG_SSL_DIR/server.key'|"     "$PG_CONF"
sudo sed -i "s|^#\?ssl_ca_file.*|ssl_ca_file = '$PG_SSL_DIR/ca.crt'|"           "$PG_CONF"

sudo sed -i "s/^host\b/hostssl/" "$PG_HBA"

# Verify PostgreSQL can actually start with new SSL config before continuing
sudo systemctl restart postgresql
if ! sudo systemctl is-active --quiet postgresql; then
  echo "ERROR: PostgreSQL failed to start after SSL config. Check logs:"
  sudo journalctl -u postgresql --no-pager -n 30
  exit 1
fi
echo "[ssl] PostgreSQL SSL verified OK"

# Enforce SSL-only connections (host → hostssl)
sudo sed -i "s/^host\b/hostssl/" "$PG_HBA"

# ── Redis ────────────────────────────────────────────────────────────────────
echo "[ssl] Configuring Redis TLS"
sudo cp "$SERVER_CERT" /etc/redis/server.crt
sudo cp "$SERVER_KEY"  /etc/redis/server.key
sudo cp "$CA_CERT"     /etc/redis/ca.crt

sudo chown redis:redis /etc/redis/server.crt /etc/redis/server.key /etc/redis/ca.crt
sudo chmod 600 /etc/redis/server.key
sudo chmod 644 /etc/redis/server.crt /etc/redis/ca.crt

# Disable plaintext port, enable TLS
sudo sed -i "s/^port .*/port 0/" /etc/redis/redis.conf

cat <<EOF | sudo tee -a /etc/redis/redis.conf > /dev/null

# TLS
tls-port 6380
tls-cert-file /etc/redis/server.crt
tls-key-file  /etc/redis/server.key
tls-ca-cert-file /etc/redis/ca.crt
tls-auth-clients no
EOF

# ── RabbitMQ ─────────────────────────────────────────────────────────────────
echo "[ssl] Configuring RabbitMQ TLS"
sudo mkdir -p /etc/rabbitmq/ssl
sudo cp "$SERVER_CERT" /etc/rabbitmq/ssl/server.crt
sudo cp "$SERVER_KEY"  /etc/rabbitmq/ssl/server.key
sudo cp "$CA_CERT"     /etc/rabbitmq/ssl/ca.crt

sudo chown -R rabbitmq:rabbitmq /etc/rabbitmq/ssl
sudo chmod 600 /etc/rabbitmq/ssl/server.key
sudo chmod 644 /etc/rabbitmq/ssl/server.crt /etc/rabbitmq/ssl/ca.crt

cat <<EOF | sudo tee /etc/rabbitmq/rabbitmq.conf > /dev/null
# Disable plaintext, enforce TLS only
listeners.tcp = none
listeners.ssl.default = 5671

ssl_options.cacertfile           = /etc/rabbitmq/ssl/ca.crt
ssl_options.certfile             = /etc/rabbitmq/ssl/server.crt
ssl_options.keyfile              = /etc/rabbitmq/ssl/server.key
ssl_options.verify               = verify_none
ssl_options.fail_if_no_peer_cert = false
EOF

# ── Expose CA cert for the public instance to retrieve ───────────────────────
sudo cp "$CA_CERT" /home/ubuntu/aform-ca.crt
sudo chown ubuntu:ubuntu /home/ubuntu/aform-ca.crt

echo "[ssl] Done — CA cert saved to /home/ubuntu/aform-ca.crt"
echo "[ssl] Copy this to the public instance to verify connections"
