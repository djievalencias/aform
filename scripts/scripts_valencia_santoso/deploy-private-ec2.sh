#!/bin/bash
set -euo pipefail

PUBLIC_EC2_SUBNET="172.31.160.0/25"
AWS_REGION="ap-southeast-3"
AWS_SECRET_NAME="group6-aform-dev"
POSTGRESQL_DOMAIN_NAME="group6-aform-dev-psql.private.devopsinstitute.id"
REDIS_DOMAIN_NAME="group6-aform-dev-redis.private.devopsinstitute.id"
RABBITMQ_DOMAIN_NAME="group6-aform-dev-rmq.private.devopsinstitute.id"
SONARQUBE_DOMAIN_NAME="group6-aform-sonarqube.private.devopsinstitute.id"

PRIVATE_IP=$(hostname -I | awk '{print $1}')

echo iptables-persistent iptables-persistent/autosave_v4 boolean true | sudo debconf-set-selections
echo iptables-persistent iptables-persistent/autosave_v6 boolean true | sudo debconf-set-selections

sudo ufw disable 2>/dev/null || true
sudo apt-get purge -y ufw 2>/dev/null || true

sudo apt-get update

sudo DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
  postgresql redis-server rabbitmq-server unzip iptables-persistent jq

if ! command -v aws >/dev/null 2>&1; then
  curl -fsSL "https://awscli.amazonaws.com/awscli-exe-linux-aarch64.zip" -o /tmp/awscliv2.zip
  unzip -q /tmp/awscliv2.zip -d /tmp
  sudo /tmp/aws/install
fi

get_secret() {
  aws secretsmanager get-secret-value \
    --secret-id "$1" --region "$AWS_REGION" \
    --query SecretString --output text
}

DB_JSON=$(get_secret    "$AWS_SECRET_NAME/database")
CACHE_JSON=$(get_secret "$AWS_SECRET_NAME/redis")
QUEUE_JSON=$(get_secret "$AWS_SECRET_NAME/rmq")

POSTGRES_USER=$(jq -r .username <<<"$DB_JSON")
POSTGRES_PASSWORD=$(jq -r .password <<<"$DB_JSON")
POSTGRES_DB=$(jq -r .database <<<"$DB_JSON")
REDIS_PASSWORD=$(jq -r .password <<<"$CACHE_JSON")
RABBITMQ_USER=$(jq -r .username <<<"$QUEUE_JSON")
RABBITMQ_PASSWORD=$(jq -r .password <<<"$QUEUE_JSON")

for v in POSTGRES_USER POSTGRES_PASSWORD POSTGRES_DB RABBITMQ_USER RABBITMQ_PASSWORD REDIS_PASSWORD; do
  if [ -z "${!v}" ]; then
    echo "ERROR: $v missing from Secrets Manager payload"
    exit 1
  fi
done

# PostgreSQL: listen + auth
PG_CONF=$(ls /etc/postgresql/*/main/postgresql.conf | head -1)
PG_HBA=$(ls /etc/postgresql/*/main/pg_hba.conf | head -1)
PG_VER_DIR=$(dirname "$PG_CONF")

sudo sed -i "s/^#\?listen_addresses *=.*/listen_addresses = '${PRIVATE_IP}, localhost'/" "$PG_CONF"
sudo sed -i "s/^#\?\s*password_encryption\s*=.*/password_encryption = scram-sha-256/" "$PG_CONF"
sudo sed -i 's/^host[[:space:]]\+/hostssl /' "$PG_HBA"
if ! sudo grep -q "$PUBLIC_EC2_SUBNET" "$PG_HBA"; then
  echo "hostssl $POSTGRES_DB $POSTGRES_USER $PUBLIC_EC2_SUBNET scram-sha-256" | sudo tee -a "$PG_HBA" >/dev/null
fi

cd /tmp
if ! sudo -u postgres psql -tAc "SELECT 1 FROM pg_roles WHERE rolname='$POSTGRES_USER'" | grep -q 1; then
  sudo -u postgres psql -c "CREATE USER $POSTGRES_USER WITH PASSWORD '$POSTGRES_PASSWORD';"
fi
if ! sudo -u postgres psql -tAc "SELECT 1 FROM pg_database WHERE datname='$POSTGRES_DB'" | grep -q 1; then
  sudo -u postgres createdb "$POSTGRES_DB" --owner="$POSTGRES_USER"
fi

# Redis base config (TLS settings done after certs)
sudo sed -i "s|^bind .*|bind 127.0.0.1 ${PRIVATE_IP} ::1|" /etc/redis/redis.conf
if grep -q "^# requirepass" /etc/redis/redis.conf; then
  sudo sed -i "s|^# requirepass .*|requirepass ${REDIS_PASSWORD}|" /etc/redis/redis.conf
else
  sudo sed -i "s|^requirepass .*|requirepass ${REDIS_PASSWORD}|" /etc/redis/redis.conf
fi
sudo sed -i 's|^#\? *tls-auth-clients .*|tls-auth-clients no|' /etc/redis/redis.conf

# Generate certs (CA serial; leaf certs in parallel)
mkdir -p ~/certs && cd ~/certs
if [ ! -f ca.crt ]; then
  openssl genrsa -out ca.key 4096
  openssl req -x509 -new -nodes -key ca.key -sha256 -days 365 \
    -subj "/CN=aform-internal-ca" -out ca.crt
fi

gen_cert() {
  local name=$1 cn=$2
  [ -f "${name}.crt" ] && return
  openssl genrsa -out "${name}.key" 2048
  openssl req -new -key "${name}.key" -subj "/CN=${cn}" -out "${name}.csr"
  cat > "${name}-san.cnf" <<EOF
subjectAltName=DNS:${cn},IP:${PRIVATE_IP}
EOF
  openssl x509 -req -in "${name}.csr" -CA ca.crt -CAkey ca.key -CAcreateserial \
    -out "${name}.crt" -days 365 -sha256 -extfile "${name}-san.cnf"
}

gen_cert postgres  "$POSTGRESQL_DOMAIN_NAME" &
gen_cert redis     "$REDIS_DOMAIN_NAME" &
gen_cert rabbitmq  "$RABBITMQ_DOMAIN_NAME" &
gen_cert sonarqube "$SONARQUBE_DOMAIN_NAME" &
wait

# PostgreSQL TLS
sudo cp postgres.crt "$PG_VER_DIR/server.crt"
sudo cp postgres.key "$PG_VER_DIR/server.key"
sudo chown postgres:postgres "$PG_VER_DIR"/server.*
sudo chmod 600 "$PG_VER_DIR/server.key"
sudo sed -i "s|^\s*#\?\s*ssl_cert_file\s*=.*|ssl_cert_file = '$PG_VER_DIR/server.crt'|" "$PG_CONF"
sudo sed -i "s|^\s*#\?\s*ssl_key_file\s*=.*|ssl_key_file = '$PG_VER_DIR/server.key'|" "$PG_CONF"

sudo systemctl restart postgresql

# RabbitMQ TLS + users
sudo mkdir -p /etc/rabbitmq/ssl
sudo cp rabbitmq.crt rabbitmq.key ca.crt /etc/rabbitmq/ssl/
sudo chown rabbitmq:rabbitmq /etc/rabbitmq/ssl/*
sudo chmod 600 /etc/rabbitmq/ssl/rabbitmq.key

sudo tee /etc/rabbitmq/rabbitmq.conf > /dev/null <<EOF
listeners.tcp = none
listeners.ssl.default = 5671

ssl_options.cacertfile = /etc/rabbitmq/ssl/ca.crt
ssl_options.certfile   = /etc/rabbitmq/ssl/rabbitmq.crt
ssl_options.keyfile    = /etc/rabbitmq/ssl/rabbitmq.key

ssl_options.verify     = verify_peer
ssl_options.fail_if_no_peer_cert = false
EOF

if ! sudo rabbitmqctl list_users 2>/dev/null | grep -qE "^${RABBITMQ_USER}\b"; then
  sudo rabbitmqctl add_user "$RABBITMQ_USER" "$RABBITMQ_PASSWORD"
  sudo rabbitmqctl set_permissions -p / "$RABBITMQ_USER" ".*" ".*" ".*"
fi
if sudo rabbitmqctl list_users 2>/dev/null | grep -qE "^guest\b"; then
  sudo rabbitmqctl delete_user guest
fi

sudo systemctl restart rabbitmq-server

# Redis TLS on port 6380 (plain port disabled)
sudo mkdir -p /etc/redis/ssl
sudo cp ca.crt redis.crt redis.key /etc/redis/ssl/
sudo chown -R redis:redis /etc/redis/ssl
sudo chmod 600 /etc/redis/ssl/redis.key

sudo sed -i 's/^port 6379/port 0/' /etc/redis/redis.conf
sudo sed -i 's|^tls-port .*|tls-port 6380|' /etc/redis/redis.conf
sudo sed -i 's|^#\? *tls-cert-file .*|tls-cert-file /etc/redis/ssl/redis.crt|' /etc/redis/redis.conf
sudo sed -i 's|^#\? *tls-key-file .*|tls-key-file /etc/redis/ssl/redis.key|' /etc/redis/redis.conf
sudo sed -i 's|^#\? *tls-ca-cert-file .*|tls-ca-cert-file /etc/redis/ssl/ca.crt|' /etc/redis/redis.conf

sudo systemctl restart redis-server

# Firewall
sudo iptables -F
sudo iptables -P INPUT ACCEPT
sudo iptables -P FORWARD ACCEPT
sudo iptables -P OUTPUT ACCEPT

sudo iptables -A INPUT -i lo -j ACCEPT
sudo iptables -A INPUT -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT

sudo iptables -A INPUT -s "$PUBLIC_EC2_SUBNET" -p tcp --dport 5432 -j ACCEPT
sudo iptables -A INPUT -s "$PUBLIC_EC2_SUBNET" -p tcp --dport 6380 -j ACCEPT
sudo iptables -A INPUT -s "$PUBLIC_EC2_SUBNET" -p tcp --dport 5671 -j ACCEPT
sudo iptables -A INPUT -s "$PUBLIC_EC2_SUBNET" -p tcp --dport 22   -j ACCEPT

sudo iptables -P INPUT DROP
sudo iptables -P FORWARD DROP

sudo netfilter-persistent save

# Weekly DB backup + cert renewal (only if helper scripts are present)
if [ -x /home/ubuntu/backup-db.sh ] && ! sudo crontab -l 2>/dev/null | grep -q "backup-db.sh"; then
  (sudo crontab -l 2>/dev/null; echo "0 3 * * 0 /home/ubuntu/backup-db.sh >> /var/log/aform-backup.log 2>&1") | sudo crontab -
fi

sudo tee /etc/logrotate.d/aform-backup > /dev/null <<EOF
/var/log/aform-backup.log {
  weekly
  rotate 4
  compress
  missingok
  notifempty
}
EOF

if [ -x /home/ubuntu/renew-certs.sh ] && ! sudo crontab -l 2>/dev/null | grep -q "renew-certs"; then
  (sudo crontab -l 2>/dev/null; echo "0 0 1 */3 * bash /home/ubuntu/renew-certs.sh >> /var/log/aform-renew-certs.log 2>&1") | sudo crontab -
fi
