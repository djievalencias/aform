#!/usr/bin/env bash
set -e

export AWS_SECRET_REGION="ap-southeast-3"
export DB_SECRET_NAME="group5-aform-riz/database"
export CACHE_SECRET_NAME="group5-aform-riz/redis"
export QUEUE_SECRET_NAME="group5-aform-riz/rmq"
export DOMAIN_NAME="group5-aform-riz.devopsinstitute.id"

REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

echo "Updating system"
sudo apt update && sudo apt upgrade -y

echo "Installing base packages and services"
sudo apt install -y \
  aws-cli jq postgresql redis-server rabbitmq-server \
  nginx certbot python3-certbot-nginx

echo "Fetching Database Credentials for Migrations..."
DB_JSON=$(aws secretsmanager get-secret-value \
  --secret-id "$DB_SECRET_NAME" \
  --region "$AWS_SECRET_REGION" \
  --query SecretString \
  --output text)

DB_HOST=$(echo "$DB_JSON" | jq -r '.host')
DB_PORT=$(echo "$DB_JSON" | jq -r '.port')
DB_USER=$(echo "$DB_JSON" | jq -r '.username')
DB_PASS=$(echo "$DB_JSON" | jq -r '.password')
DB_NAME=$(echo "$DB_JSON" | jq -r '.database')

DATABASE_URL="postgresql://${DB_USER}:${DB_PASS}@${DB_HOST}:${DB_PORT}/${DB_NAME}?sslmode=require"

echo "Testing the services"
for svc in postgresql redis-server rabbitmq-server; do
  if ! sudo systemctl is-active --quiet "$svc"; then
    echo "ERROR: $svc is not running. Aborting."
    exit 1
  fi
done

# there should be an if else around here, if the service is not running then stop.

echo "Configuring PostgreSQL"
sudo -u postgres psql -c "CREATE USER aform WITH PASSWORD 'aform';" || true
sudo -u postgres psql -c "CREATE DATABASE aform OWNER aform;" || true

echo "Preparing application directory"
sudo mkdir -p /opt/aform
# failsafe if the deploy.sh does not work
sudo useradd --system --home /opt/aform --shell /usr/sbin/nologin aform || true
sudo chown -R aform:aform /opt/aform

echo "Running migrations"
set -a && source /opt/aform/.env && set +a
psql "$DATABASE_URL" -f /opt/aform/migrations/001_init.sql

echo "Seeding admin"
ADMIN_EXISTS=$(cd /tmp && sudo -u postgres psql -d aform -tAc "SELECT COUNT(*) FROM admins;")
if [ "$ADMIN_EXISTS" -eq "0" ]; then
  sudo -u aform /opt/aform/bin/seed
else
  echo "Admin already exists, skipping seed."
fi

echo "Setting up systemd services"
cat <<'EOF' | sudo tee /etc/systemd/system/aform-server.service
[Unit]
Description=aform web server
After=network.target postgresql.service redis.service rabbitmq-server.service

[Service]
User=aform
WorkingDirectory=/opt/aform
EnvironmentFile=/opt/aform/.env
ExecStart=/opt/aform/bin/server
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
EOF

cat <<'EOF' | sudo tee /etc/systemd/system/aform-worker.service
[Unit]
Description=aform submission worker
After=network.target postgresql.service rabbitmq-server.service

[Service]
User=aform
WorkingDirectory=/opt/aform
EnvironmentFile=/opt/aform/.env
ExecStart=/opt/aform/bin/worker
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
EOF

sudo systemctl daemon-reload

echo "Setting up Nginx"
cat <<'EOF' | sudo tee /etc/nginx/sites-available/aform
server {
    listen 80;
    server_name group5-aform-riz.devopsinstitute.id;

    location /static/ {
        alias /opt/aform/static/;
        expires 7d;
    }

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
EOF

sudo ln -sf /etc/nginx/sites-available/aform /etc/nginx/sites-enabled/
sudo rm -f /etc/nginx/sites-enabled/default
sudo systemctl restart nginx

echo "Systemd activation"

sudo systemctl enable --now aform-server aform-worker

echo "Certbot setup"
sudo certbot --nginx -d group5-aform-riz.devopsinstitute.id

sudo nginx -t
sudo systemctl reload nginx

