#!/bin/bash
set -euo pipefail

APP_DIR="/opt/aform"
APP_USER="aform"
EC2_USER="ubuntu"
PRIVATE_EC2_HOST="172.31.160.251"
AWS_BUCKET_NAME="group6-aform-dev-app-bucket"
AWS_REGION="ap-southeast-3"
AWS_SECRET_NAME="group6-aform-dev"
DOMAIN_NAME="group6-aform-dev.devopsinstitute.id"
SONARQUBE_DOMAIN_NAME="group6-aform-sonarqube.devopsinstitute.id"
SONARQUBE_PRIVATE_HOST="172.31.160.237"
LETSENCRYPT_EMAIL="dvsantoso26@dev1.idserve.net"

echo iptables-persistent iptables-persistent/autosave_v4 boolean true | sudo debconf-set-selections
echo iptables-persistent iptables-persistent/autosave_v6 boolean true | sudo debconf-set-selections

sudo ufw disable 2>/dev/null || true
sudo apt-get purge -y ufw 2>/dev/null || true

sudo apt-get update

sudo DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
  postgresql-client nginx curl git certbot python3-certbot-nginx fail2ban unzip iptables-persistent jq

if ! command -v aws >/dev/null 2>&1; then
  curl -fsSL "https://awscli.amazonaws.com/awscli-exe-linux-aarch64.zip" -o /tmp/awscliv2.zip
  unzip -q /tmp/awscliv2.zip -d /tmp
  sudo /tmp/aws/install
fi

sudo mkdir -p "$APP_DIR"
sudo chown -R "$USER:$(id -gn)" "$APP_DIR"
cd "$APP_DIR"

if [ ! -d "$APP_DIR/.git" ]; then
  git clone git@bitbucket.org:academytools/aform-group6.git "$APP_DIR" \
    --config core.sshCommand="ssh -i ~/.ssh/id_ed25519 -o StrictHostKeyChecking=no"
else
  git pull --ff-only
fi

# Build DATABASE_URL from the database secret to bootstrap migrations
get_secret() {
  aws secretsmanager get-secret-value \
    --secret-id "$1" --region "$AWS_REGION" \
    --query SecretString --output text
}

DB_JSON=$(get_secret "$AWS_SECRET_NAME/database")

DATABASE_URL=$(jq -r '
  "postgres://\(.username):\(.password|@uri)@\(.host):\(.port)/\(.database)"
  + "?sslmode=\(.sslmode // "verify-full")"
  + "&sslrootcert=\(.sslrootcert // "/etc/ssl/aform-ca.crt")"
' <<<"$DB_JSON")

# .env — leave runtime URLs commented (loaded from AWS at runtime), set static bits
if [ ! -f .env ]; then
  cp .env.example .env
fi
sed -i "s|^DATABASE_URL=|# DATABASE_URL=|"       .env
sed -i "s|^REDIS_URL=|# REDIS_URL=|"             .env
sed -i "s|^RABBITMQ_URL=|# RABBITMQ_URL=|"       .env
sed -i "s|^S3_ACCESS_KEY=.*|# S3_ACCESS_KEY=|"   .env
sed -i "s|^S3_SECRET_KEY=.*|# S3_SECRET_KEY=|"   .env
sed -i "s|^S3_BUCKET=.*|S3_BUCKET=$AWS_BUCKET_NAME|" .env
sed -i "s|^S3_REGION=.*|S3_REGION=$AWS_REGION|"      .env
sed -i "s|^AWS_SECRET_SOURCE=.*|AWS_SECRET_SOURCE=DEFAULT_SERVER|" .env
grep -q "^AWS_SECRET_REGION=" .env || echo "AWS_SECRET_REGION=$AWS_REGION" >> .env
grep -q "^DB_SECRET_NAME="    .env || echo "DB_SECRET_NAME=$AWS_SECRET_NAME/database" >> .env
grep -q "^CACHE_SECRET_NAME=" .env || echo "CACHE_SECRET_NAME=$AWS_SECRET_NAME/redis" >> .env
grep -q "^QUEUE_SECRET_NAME=" .env || echo "QUEUE_SECRET_NAME=$AWS_SECRET_NAME/rmq" >> .env

set -a && source .env && set +a

# Pre-built binaries from build-linux.sh
sudo mkdir -p "$APP_DIR/bin"
for b in seed worker server; do
  [ -f "/tmp/$b" ] && sudo mv "/tmp/$b" "$APP_DIR/bin/"
done
sudo chmod +x "$APP_DIR/bin"/{seed,worker,server}

# CA cert from private EC2 — needed by Go (system trust store) and by psql for migrations
sudo mkdir -p "$APP_DIR/certs"
sudo chown "$USER:$(id -gn)" "$APP_DIR/certs"
if [ ! -f "$APP_DIR/certs/ca.crt" ] && [ -n "$PRIVATE_EC2_HOST" ]; then
  scp -o StrictHostKeyChecking=no \
    "$EC2_USER@$PRIVATE_EC2_HOST:~/certs/ca.crt" "$APP_DIR/certs/ca.crt"
  sudo chmod 644 "$APP_DIR/certs/ca.crt"
fi
if [ -f "$APP_DIR/certs/ca.crt" ]; then
  sudo cp "$APP_DIR/certs/ca.crt" /usr/local/share/ca-certificates/aform-ca.crt
  sudo update-ca-certificates
  sudo cp "$APP_DIR/certs/ca.crt" /etc/ssl/aform-ca.crt
fi

# Migrations (libpq >= 16 honors sslrootcert=system via the URL, else add &sslrootcert=/etc/ssl/aform-ca.crt)
psql "$DATABASE_URL" -f migrations/001_init.sql || true

# Firewall
sudo iptables -F
sudo iptables -P INPUT ACCEPT
sudo iptables -P FORWARD ACCEPT
sudo iptables -P OUTPUT ACCEPT

sudo iptables -A INPUT  -i lo -j ACCEPT
sudo iptables -A OUTPUT -o lo -j ACCEPT
sudo iptables -A INPUT  -m conntrack --ctstate ESTABLISHED,RELATED -j ACCEPT
sudo iptables -A OUTPUT -m conntrack --ctstate ESTABLISHED,RELATED -j ACCEPT

sudo iptables -A INPUT -p tcp --dport 80 -j ACCEPT
sudo iptables -A INPUT -p tcp --dport 8080 -j ACCEPT
sudo iptables -A INPUT -p tcp --dport 443 -j ACCEPT
sudo iptables -A INPUT -p tcp --dport 22 -m conntrack --ctstate NEW \
  -m limit --limit 3/min --limit-burst 3 -j ACCEPT
sudo iptables -A INPUT -p tcp --dport 22 -m conntrack --ctstate NEW -j DROP

sudo iptables -A OUTPUT -p udp --dport 53 -j ACCEPT
sudo iptables -A OUTPUT -p tcp --dport 53 -j ACCEPT

sudo iptables -P INPUT  DROP
sudo iptables -P FORWARD DROP
sudo iptables -P OUTPUT ACCEPT

sudo netfilter-persistent save

# App user + systemd units
if ! id "$APP_USER" >/dev/null 2>&1; then
  sudo useradd --system --home "$APP_DIR" --shell /usr/sbin/nologin "$APP_USER"
fi
sudo chown -R "$APP_USER:$APP_USER" "$APP_DIR"

sudo tee /etc/systemd/system/aform-server.service > /dev/null <<'EOF'
[Unit]
Description=aform web server
After=network.target

[Service]
User=aform
WorkingDirectory=/opt/aform
EnvironmentFile=/opt/aform/.env
Environment=SSL_CERT_FILE=/etc/ssl/aform-ca.crt
ExecStart=/opt/aform/bin/server
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
EOF

sudo tee /etc/systemd/system/aform-worker.service > /dev/null <<'EOF'
[Unit]
Description=aform submission worker
After=network.target

[Service]
User=aform
WorkingDirectory=/opt/aform
EnvironmentFile=/opt/aform/.env
Environment=SSL_CERT_FILE=/etc/ssl/aform-ca.crt
ExecStart=/opt/aform/bin/worker
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
EOF

sudo systemctl daemon-reload
sudo systemctl restart aform-server aform-worker
sudo systemctl status aform-server aform-worker --no-pager

# Nginx hardening
if [ ! -f /etc/nginx/conf.d/hardening.conf ]; then
  sudo tee /etc/nginx/conf.d/hardening.conf > /dev/null <<'NGINX'
client_body_timeout 7s;
client_header_timeout 7s;
keepalive_timeout 30s;
send_timeout 10s;

limit_conn_zone $binary_remote_addr zone=conn_limit_per_ip:10m;
limit_conn conn_limit_per_ip 10;
limit_req_zone $binary_remote_addr zone=req_limit_per_ip:10m rate=10r/s;

client_header_buffer_size 1k;
large_client_header_buffers 4 8k;
client_body_buffer_size 8k;
client_max_body_size 5m;

add_header X-Frame-Options "SAMEORIGIN" always;
add_header X-Content-Type-Options "nosniff" always;
add_header X-XSS-Protection "1; mode=block" always;
NGINX
fi

# Issue Let's Encrypt cert
if [ ! -f "/etc/letsencrypt/live/$DOMAIN_NAME/fullchain.pem" ]; then
  sudo tee /etc/nginx/sites-available/aform > /dev/null <<EOF
server {
  listen 80;
  server_name $DOMAIN_NAME;
  location / { proxy_pass http://127.0.0.1:8080; }
}
EOF
  sudo ln -sf /etc/nginx/sites-available/aform /etc/nginx/sites-enabled/aform
  sudo rm -f /etc/nginx/sites-enabled/default
  sudo nginx -t && sudo systemctl restart nginx
  sudo certbot certonly --nginx -d "$DOMAIN_NAME" \
    --non-interactive --agree-tos -m "$LETSENCRYPT_EMAIL"
fi

# Issue Let's Encrypt cert for the sonarqube domain (port 80 must be reachable; DNS must resolve)
if [ ! -f "/etc/letsencrypt/live/$SONARQUBE_DOMAIN_NAME/fullchain.pem" ]; then
  sudo certbot certonly --nginx -d "$SONARQUBE_DOMAIN_NAME" \
    --non-interactive --agree-tos -m "$LETSENCRYPT_EMAIL"
fi

sudo tee /etc/nginx/sites-available/sonarqube > /dev/null <<EOF
server {
  listen 80;
  server_name $SONARQUBE_DOMAIN_NAME;
  return 301 https://\$host\$request_uri;
}

server {
  listen 443 ssl;
  server_name $SONARQUBE_DOMAIN_NAME;

  ssl_certificate     /etc/letsencrypt/live/$SONARQUBE_DOMAIN_NAME/fullchain.pem;
  ssl_certificate_key /etc/letsencrypt/live/$SONARQUBE_DOMAIN_NAME/privkey.pem;
  include /etc/letsencrypt/options-ssl-nginx.conf;
  ssl_dhparam /etc/letsencrypt/ssl-dhparams.pem;

  add_header Strict-Transport-Security "max-age=63072000; includeSubDomains" always;

  access_log /var/log/nginx/sonarqube.access.log;
  error_log  /var/log/nginx/sonarqube.error.log;

  client_max_body_size 32m;

  location / {
    proxy_pass         http://$SONARQUBE_PRIVATE_HOST:9000;
    proxy_http_version 1.1;

    proxy_set_header Host              \$host;
    proxy_set_header X-Real-IP         \$remote_addr;
    proxy_set_header X-Forwarded-For   \$proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto \$scheme;

    # WebSocket / SSE for live UI updates
    proxy_set_header Upgrade           \$http_upgrade;
    proxy_set_header Connection        "upgrade";

    proxy_connect_timeout 5s;
    proxy_send_timeout    60s;
    proxy_read_timeout    60s;
  }
}
EOF

sudo ln -sf /etc/nginx/sites-available/sonarqube /etc/nginx/sites-enabled/sonarqube
  
# Final TLS-enabled nginx config
sudo tee /etc/nginx/sites-available/aform > /dev/null <<EOF
server {
  listen 80;
  server_name $DOMAIN_NAME;
  return 301 https://\$host\$request_uri;
}

server {
  listen 443 ssl;
  server_name $DOMAIN_NAME;
  server_tokens off;

  ssl_certificate /etc/letsencrypt/live/$DOMAIN_NAME/fullchain.pem;
  ssl_certificate_key /etc/letsencrypt/live/$DOMAIN_NAME/privkey.pem;
  include /etc/letsencrypt/options-ssl-nginx.conf;
  ssl_dhparam /etc/letsencrypt/ssl-dhparams.pem;

  limit_req zone=req_limit_per_ip burst=20 nodelay;
  limit_conn conn_limit_per_ip 10;

  location /static/ {
    alias $APP_DIR/static/;
    expires 7d;
  }

  location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_request_buffering on;
    proxy_connect_timeout 5s;
    proxy_send_timeout 10s;
    proxy_read_timeout 10s;
    proxy_http_version 1.1;
    proxy_set_header Host \$host;
    proxy_set_header X-Real-IP \$remote_addr;
    proxy_set_header X-Forwarded-For \$proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto \$scheme;
  }

  location ~ /\.(?!well-known).* {
    return 404;
    access_log off;
    log_not_found off;
  }
}
EOF

sudo ln -sf /etc/nginx/sites-available/aform /etc/nginx/sites-enabled/aform
sudo rm -f /etc/nginx/sites-enabled/default
sudo nginx -t && sudo systemctl restart nginx

# Fail2Ban
sudo tee /etc/fail2ban/filter.d/nginx-slowloris.conf > /dev/null <<'EOF'
[Definition]
failregex = ^<HOST> .* "(GET|POST|HEAD).*HTTP.*" 408
            ^<HOST> .* "(GET|POST|HEAD).*HTTP.*" 400
            ^<HOST> \- \- \[\] "\w+ \S+ HTTP/\d\.\d" 499
ignoreregex =
EOF

sudo tee /etc/fail2ban/jail.local > /dev/null <<'EOF'
[nginx-slowloris]
enabled = true
persistent = true
filter = nginx-slowloris
port = http,https
logpath = /var/log/nginx/access.log
logencoding = utf-8
maxretry = 5
findtime = 30
bantime = 172800
action = iptables-multiport[name=nginx, port="http,https", protocol=tcp]

[sshd]
enabled = true
port = ssh
logpath = /var/log/auth.log
maxretry = 5
findtime = 300
bantime = 3600
EOF

if [ -f /etc/fail2ban/jail.d/defaults-debian.conf ]; then
  sudo mv /etc/fail2ban/jail.d/defaults-debian.conf /etc/fail2ban/jail.d/defaults-debian.conf.bak
fi

sudo systemctl enable fail2ban
sudo systemctl restart fail2ban

# SYN flood protection
if ! grep -q "net.ipv4.tcp_syncookies" /etc/sysctl.conf; then
  sudo tee -a /etc/sysctl.conf > /dev/null <<'EOF'

# SYN flood protection
net.ipv4.tcp_syncookies = 1
net.ipv4.tcp_syn_retries = 2
net.ipv4.tcp_synack_retries = 2
net.ipv4.tcp_max_syn_backlog = 2048
EOF
fi
sudo sysctl -p
