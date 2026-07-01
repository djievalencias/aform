#!/usr/bin/env bash
set -euo pipefail

DOMAIN_NAME="${DOMAIN_NAME:-group6-aform-staging.devopsinstitute.id}"
RUN_MIGRATIONS="${RUN_MIGRATIONS:-true}"
RUN_SEED="${RUN_SEED:-true}"
ENABLE_CERTBOT="${ENABLE_CERTBOT:-true}"

AWS_SECRET_REGION="${AWS_SECRET_REGION:-ap-southeast-3}"
DB_SECRET_NAME="${DB_SECRET_NAME:-group6-aform/database}"
CACHE_SECRET_NAME="${CACHE_SECRET_NAME:-group6-aform/redis}"
QUEUE_SECRET_NAME="${QUEUE_SECRET_NAME:-group6-aform/rmq}"
DB_SSLMODE="${DB_SSLMODE:-disable}"

BOOTSTRAP_PRIVATE="${BOOTSTRAP_PRIVATE:-true}"
PRIVATE_HOST="${PRIVATE_HOST:-group6-aform-staging.private.devopsinstitute.id}"
PRIVATE_USER="${PRIVATE_USER:-ubuntu}"
PRIVATE_DB_SCRIPT_PATH="${PRIVATE_DB_SCRIPT_PATH:-/home/ubuntu/scripts/db.sh}"
APP_PRIVATE_CIDR="${APP_PRIVATE_CIDR:-$(hostname -I | awk '{print $1}')/32}"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

log() {
  echo "[public] $*"
}

fail() {
  echo "ERROR: $*" >&2
  exit 1
}

require_file() {
  [ -f "$1" ] || fail "missing file: $1"
}

require_file "${SCRIPT_DIR}/configs/nginx-global.conf"
require_file "${SCRIPT_DIR}/configs/config.json"
require_file "${SCRIPT_DIR}/configs/prometheus.yaml"

fetch_secret_json() {
  local secret_id="$1"
  aws secretsmanager get-secret-value \
    --secret-id "$secret_id" \
    --region "$AWS_SECRET_REGION" \
    --query SecretString \
    --output text
}

urlencode() {
  printf '%s' "$1" | jq -sRr @uri
}

write_env_var() {
  local key="$1"
  local value="$2"
  printf "%s=%q\n" "$key" "$value"
}

build_db_url_from_secret() {
  local db_json="$1"

  local host port user pass name
  host="$(echo "$db_json" | jq -r '.host // empty')"
  port="$(echo "$db_json" | jq -r '(.port // 5432) | tostring')"
  user="$(echo "$db_json" | jq -r '.username // .user // empty')"
  pass="$(echo "$db_json" | jq -r '.password // empty')"
  name="$(echo "$db_json" | jq -r '.database // .dbname // empty')"

  [ -n "$host" ] || fail "DB secret missing host"
  [ -n "$user" ] || fail "DB secret missing username"
  [ -n "$pass" ] || fail "DB secret missing password"
  [ -n "$name" ] || fail "DB secret missing database"

  local user_enc pass_enc
  user_enc="$(urlencode "$user")"
  pass_enc="$(urlencode "$pass")"

  echo "postgresql://${user_enc}:${pass_enc}@${host}:${port}/${name}?sslmode=verify-full&sslrootcert=/etc/ssl/aform-ca.crt"
}

build_redis_url_from_secret() {
  local cache_json="$1"

  local host user pass
  host="$(echo "$cache_json" | jq -r '.addr // empty' | cut -d: -f1)"
  user="$(echo "$cache_json" | jq -r '.user // empty')"
  pass="$(echo "$cache_json" | jq -r '.password // empty')"

  [ -n "$host" ] || fail "Redis secret missing addr/host"
  [ -n "$pass" ] || fail "Redis secret missing password"

  local pass_enc
  pass_enc="$(urlencode "$pass")"

  if [ -n "$user" ]; then
    echo "rediss://$(urlencode "$user"):${pass_enc}@${host}:6380/0"
  else
    echo "rediss://:${pass_enc}@${host}:6380/0"
  fi
}

build_rmq_url_from_secret() {
  local rmq_json="$1"

  local host port user pass vhost
  host="$(echo "$rmq_json"  | jq -r '.host // empty')"
  user="$(echo "$rmq_json"  | jq -r '.username // .user // empty')"
  pass="$(echo "$rmq_json"  | jq -r '.password // empty')"
  vhost="$(echo "$rmq_json" | jq -r '.vhost // "/"')"

  [ -n "$host" ] || fail "RabbitMQ secret missing host"
  [ -n "$user" ] || fail "RabbitMQ secret missing username"
  [ -n "$pass" ] || fail "RabbitMQ secret missing password"

  local user_enc pass_enc vhost_enc
  user_enc="$(urlencode "$user")"
  pass_enc="$(urlencode "$pass")"
  vhost_enc="$(urlencode "$vhost")"

  echo "amqps://${user_enc}:${pass_enc}@${host}:5671/${vhost_enc}"
}

log "Updating packages"
sudo apt update && sudo apt upgrade -y

log "Installing runtime packages"
sudo apt install -y nginx postgresql-client awscli jq openssh-client certbot python3-certbot-nginx

require_file "/opt/aform/migrations/001_init.sql"
require_file "${SCRIPT_DIR}/configs/aform-server.service"
require_file "${SCRIPT_DIR}/configs/aform-worker.service"
require_file "${SCRIPT_DIR}/configs/nginx.conf"

log "Hardening SSH on public host"
printf 'PubkeyAuthentication yes\nPasswordAuthentication no\nPermitRootLogin no\n' \
  | sudo tee /etc/ssh/sshd_config.d/99-aform-hardening.conf > /dev/null
sudo sshd -t && sudo systemctl reload ssh

log "Fetching secrets from AWS Secrets Manager"
DB_SECRET_RAW="$(fetch_secret_json "$DB_SECRET_NAME")"
CACHE_SECRET_RAW="$(fetch_secret_json "$CACHE_SECRET_NAME")"
QUEUE_SECRET_RAW="$(fetch_secret_json "$QUEUE_SECRET_NAME")"

if [ "${BOOTSTRAP_PRIVATE}" = "true" ]; then
  [ -n "${SSH_AUTH_SOCK:-}" ] || fail "SSH agent forwarding not available. Connect with ssh -A first."

  LOCAL_DB_SCRIPT="${SCRIPT_DIR}/db.sh"
  LOCAL_SSL_SCRIPT="${SCRIPT_DIR}/ssl_setup.sh"
  PRIVATE_SSL_SCRIPT_PATH="$(dirname "$PRIVATE_DB_SCRIPT_PATH")/ssl_setup.sh"

  require_file "$LOCAL_DB_SCRIPT"
  require_file "$LOCAL_SSL_SCRIPT"

  # Wait for private instance SSH to be ready
  log "Waiting for private instance SSH to be ready"
  for i in $(seq 1 30); do
    if ssh -o StrictHostKeyChecking=accept-new \
          -o ConnectTimeout=5 \
          -o BatchMode=yes \
          "${PRIVATE_USER}@${PRIVATE_HOST}" "exit" 2>/dev/null; then
      log "Private instance SSH is ready"
      break
    fi
    if [ "$i" = "30" ]; then
      fail "Private instance SSH not ready after 5 minutes"
    fi
    echo "Attempt $i/30 — retrying in 10s..."
    sleep 10
  done

  log "Hardening SSH on private host"
  ssh -o StrictHostKeyChecking=accept-new -o ConnectTimeout=10 \
    "${PRIVATE_USER}@${PRIVATE_HOST}" \
    "sudo rm -f /etc/ssh/sshd_config.d/99-aform-hardening.conf && \
    printf 'PubkeyAuthentication yes\nPasswordAuthentication no\nPermitRootLogin no\n' \
    | sudo tee /etc/ssh/sshd_config.d/99-aform-hardening.conf > /dev/null && \
    sudo sshd -t && sudo systemctl reload ssh"

  sleep 5  

  log "Copying db.sh and ssl_setup.sh to private host"
  ssh -o StrictHostKeyChecking=accept-new -o ConnectTimeout=10 \
    "${PRIVATE_USER}@${PRIVATE_HOST}" \
    "mkdir -p \"$(dirname "$PRIVATE_DB_SCRIPT_PATH")\""

  scp -o StrictHostKeyChecking=accept-new -o ConnectTimeout=10 \
    "$LOCAL_DB_SCRIPT" "${PRIVATE_USER}@${PRIVATE_HOST}:$PRIVATE_DB_SCRIPT_PATH"

  scp -o StrictHostKeyChecking=accept-new -o ConnectTimeout=10 \
    "$LOCAL_SSL_SCRIPT" "${PRIVATE_USER}@${PRIVATE_HOST}:$PRIVATE_SSL_SCRIPT_PATH"

  ssh -o StrictHostKeyChecking=accept-new -o ConnectTimeout=10 \
    "${PRIVATE_USER}@${PRIVATE_HOST}" \
    "chmod +x \"$PRIVATE_DB_SCRIPT_PATH\" \"$PRIVATE_SSL_SCRIPT_PATH\""

  log "Bootstrapping private services with injected credentials"
  TMP_PRIVATE_ENV="$(mktemp)"
  trap 'rm -f "$TMP_PRIVATE_ENV"' EXIT

  {
    DB_NAME_BOOT="$(echo "$DB_SECRET_RAW" | jq -r '.database // .dbname // "aform"')"
    DB_USER_BOOT="$(echo "$DB_SECRET_RAW" | jq -r '.username // .user // "aform"')"
    DB_PASS_BOOT="$(echo "$DB_SECRET_RAW" | jq -r '.password // empty')"
    REDIS_PASS_BOOT="$(echo "$CACHE_SECRET_RAW" | jq -r '.password // empty')"
    RMQ_USER_BOOT="$(echo "$QUEUE_SECRET_RAW" | jq -r '.username // .user // "aform"')"
    RMQ_PASS_BOOT="$(echo "$QUEUE_SECRET_RAW" | jq -r '.password // empty')"
    RMQ_VHOST_BOOT="$(echo "$QUEUE_SECRET_RAW" | jq -r '.vhost // "/"')"

    write_env_var "DB_NAME"          "$DB_NAME_BOOT"
    write_env_var "DB_USER"          "$DB_USER_BOOT"
    write_env_var "DB_PASS"          "$DB_PASS_BOOT"
    write_env_var "REDIS_PASSWORD"   "$REDIS_PASS_BOOT"
    write_env_var "RMQ_USER"         "$RMQ_USER_BOOT"
    write_env_var "RMQ_PASS"         "$RMQ_PASS_BOOT"
    write_env_var "RMQ_VHOST"        "$RMQ_VHOST_BOOT"
    write_env_var "APP_PRIVATE_CIDR" "$APP_PRIVATE_CIDR"
  } > "$TMP_PRIVATE_ENV"

  scp -o StrictHostKeyChecking=accept-new -o ConnectTimeout=10 \
    "$TMP_PRIVATE_ENV" "${PRIVATE_USER}@${PRIVATE_HOST}:/tmp/private.env"

  ssh -o StrictHostKeyChecking=accept-new -o ConnectTimeout=10 \
    "${PRIVATE_USER}@${PRIVATE_HOST}" \
    "set -euo pipefail; set -a; source /tmp/private.env; set +a; sudo --preserve-env=DB_NAME,DB_USER,DB_PASS,REDIS_PASSWORD,RMQ_USER,RMQ_PASS,RMQ_VHOST,APP_PRIVATE_CIDR bash '$PRIVATE_DB_SCRIPT_PATH'; rm -f /tmp/private.env"

  rm -f "$TMP_PRIVATE_ENV"

  log "Retrieving CA cert from private instance"
  scp -o StrictHostKeyChecking=accept-new -o ConnectTimeout=10 \
    "${PRIVATE_USER}@${PRIVATE_HOST}:/home/ubuntu/aform-ca.crt" \
    /tmp/aform-ca.crt
  sudo mv /tmp/aform-ca.crt /etc/ssl/aform-ca.crt
  sudo chmod 644 /etc/ssl/aform-ca.crt

  ssh -o StrictHostKeyChecking=accept-new -o ConnectTimeout=10 \
    "${PRIVATE_USER}@${PRIVATE_HOST}" \
    "rm -f /home/ubuntu/aform-ca.crt"
fi

if [ "${RUN_MIGRATIONS}" = "true" ]; then
  log "Running migrations"
  DATABASE_URL="$(build_db_url_from_secret "$DB_SECRET_RAW")"
  PGSSLROOTCERT=/etc/ssl/aform-ca.crt psql "$DATABASE_URL" -f /opt/aform/migrations/001_init.sql
fi

if [ "${RUN_SEED}" = "true" ]; then
  log "Running seed"
  sudo -u aform env -i \
    HOME=/opt/aform \
    PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin \
    AWS_SECRET_SOURCE=DEFAULT_SERVER \
    AWS_SECRET_REGION="$AWS_SECRET_REGION" \
    DB_SECRET_NAME="$DB_SECRET_NAME" \
    CACHE_SECRET_NAME="$CACHE_SECRET_NAME" \
    QUEUE_SECRET_NAME="$QUEUE_SECRET_NAME" \
    PGSSLMODE=require \
    PGSSLROOTCERT=/etc/ssl/aform-ca.crt \
    /opt/aform/bin/seed
fi

log "Installing systemd service units"
sudo cp "${SCRIPT_DIR}/configs/aform-server.service" /etc/systemd/system/aform-server.service
sudo cp "${SCRIPT_DIR}/configs/aform-worker.service" /etc/systemd/system/aform-worker.service

sudo systemctl daemon-reload
sudo systemctl enable --now aform-server aform-worker

log "Configuring nginx"
sudo cp "${SCRIPT_DIR}/configs/nginx-global.conf" /etc/nginx/conf.d/aform-global.conf
sudo cp "${SCRIPT_DIR}/configs/nginx.conf" /etc/nginx/sites-available/aform
sudo sed -i "s/server_name _.*/server_name ${DOMAIN_NAME};/" /etc/nginx/sites-available/aform
sudo ln -sf /etc/nginx/sites-available/aform /etc/nginx/sites-enabled/aform
sudo rm -f /etc/nginx/sites-enabled/default
sudo nginx -t
sudo systemctl restart nginx

if [ "${ENABLE_CERTBOT}" = "true" ]; then
  log "Issuing TLS certificate"

  if sudo certbot certificates -d "${DOMAIN_NAME}" 2>/dev/null | grep -q "VALID"; then
    log "Certificate already valid — reinstalling into nginx"
    sudo certbot install --nginx \
      --cert-name "${DOMAIN_NAME}" \
      --reinstall \
      --non-interactive
  else
    log "Requesting new certificate"
    sudo certbot --nginx \
      -d "${DOMAIN_NAME}" \
      --non-interactive \
      --agree-tos \
      -m "admin@${DOMAIN_NAME}"
  fi

  sudo nginx -t
  sudo systemctl reload nginx
fi

log "Configuring UFW for public instance"
sudo ufw --force reset
sudo ufw default deny incoming
sudo ufw default allow outgoing

# sudo ufw allow from 114.8.207.53   to any port 22 proto tcp comment "hotspot"
# sudo ufw allow from 119.235.223.16 to any port 22 proto tcp comment "wifi rumah"
# sudo ufw allow from 114.8.207.230  to any port 22 proto tcp comment "hotspot 2"
# sudo ufw allow from 103.119.145.162 to any port 22 proto tcp comment "kantor"

sudo ufw allow 80/tcp
sudo ufw allow 443/tcp

sudo ufw --force enable
sudo ufw status verbose

log "Cleaning up temporary and sensitive files"
rm -f /tmp/private.env
rm -f /tmp/aform-ca.crt
sudo find /opt/aform -type f \( \
  -name "*.bak" \
  -o -name "*.old" \
  -o -name "*.tmp" \
  -o -name "private.env" \
  -o -name "*.env" \
\) -delete
history -c

# log "Installing CloudWatch Agent"
# wget -q https://amazoncloudwatch-agent.s3.amazonaws.com/ubuntu/arm64/latest/amazon-cloudwatch-agent.deb -O /tmp/amazon-cloudwatch-agent.deb
# sudo dpkg -i -E /tmp/amazon-cloudwatch-agent.deb

# log "Configuring Prometheus and CloudWatch Agent"
# sudo mkdir -p /opt/aws/amazon-cloudwatch-agent/etc/
# sudo cp "${SCRIPT_DIR}/configs/prometheus.yaml" /opt/aws/amazon-cloudwatch-agent/etc/prometheus.yaml
# sudo /opt/aws/amazon-cloudwatch-agent/bin/amazon-cloudwatch-agent-ctl -a fetch-config -m ec2 -s -c file:"${SCRIPT_DIR}/configs/config.json"

# TOKEN=$(curl -X PUT "http://169.254.169.254/latest/api/token" -H "X-aws-ec2-metadata-token-ttl-seconds: 21600" -s)
# INSTANCE_ID=$(curl -H "X-aws-ec2-metadata-token: $TOKEN" -s http://169.254.169.254/latest/meta-data/instance-id)
# sudo sed -i "s/i-0480ee1fd58219457/${INSTANCE_ID}/g" "${SCRIPT_DIR}/configs/dashboard.json"

# aws cloudwatch put-dashboard \
#     --dashboard-name "group5-aform-riz-dashboard" \
#     --dashboard-body file://"${SCRIPT_DIR}/configs/dashboard.json" \
#     --region ap-southeast-3

log "Done"

# Must be last — deletes the running script's directory
# rm -f /tmp/amazon-cloudwatch-agent.deb
sudo rm -rf /opt/aform/migrations
sudo rm -rf /opt/aform/scripts
