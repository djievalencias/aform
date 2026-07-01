#!/bin/bash
set -euo pipefail

source /etc/aform/deploy.conf

APP_DIR="/opt/aform"
APP_USER="aform"
VERSION="${1:-latest}"
S3_PATH="s3://$ARTIFACT_BUCKET/$ENV/$VERSION"

echo "[deploy] env=$ENV version=$VERSION source=$S3_PATH"

# Pull binaries from S3 (instance IAM role provides credentials)
sudo mkdir -p "$APP_DIR/bin"
for b in server worker seed; do
  sudo aws s3 cp --region "$AWS_REGION" "$S3_PATH/$b" "$APP_DIR/bin/$b"
done
sudo chmod +x "$APP_DIR/bin"/{server,worker,seed}
sudo chown -R "$APP_USER:$APP_USER" "$APP_DIR/bin"

# Restart services
sudo systemctl restart aform-server aform-worker
sudo systemctl status aform-server aform-worker --no-pager
