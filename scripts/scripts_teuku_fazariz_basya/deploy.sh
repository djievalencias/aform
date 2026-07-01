#!/bin/bash
# deploy.sh — pull built binaries from S3 and restart aform services.
#
# Runs on the EC2 instance hosting the aform app (dev, staging, or prod).
# Uses the instance IAM role for S3 auth (no static credentials needed).
#
# Reads /etc/aform/deploy.conf for environment-specific config:
#   ARTIFACT_BUCKET=group6-aform-artifacts-bucket
#   ENV=dev|staging|prod
#   AWS_REGION=ap-southeast-3
#
# Usage:
#   sudo /opt/aform/deploy.sh                # pulls <env>/latest/
#   sudo /opt/aform/deploy.sh v0.3.1-dev     # pulls <env>/v0.3.1-dev/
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

echo "[deploy] installing frontend assets"
TMP_TAR="$(mktemp --suffix=.tar.gz)"
sudo aws s3 cp --region "$AWS_REGION" "$S3_PATH/frontend.tar.gz" "$TMP_TAR"
sudo rm -rf "$APP_DIR/templates" "$APP_DIR/static"
sudo tar -xzf "$TMP_TAR" -C "$APP_DIR"
sudo chown -R "$APP_USER:$APP_USER" "$APP_DIR/templates" "$APP_DIR/static"
rm -f "$TMP_TAR"

sudo systemctl restart aform-server aform-worker
sudo systemctl status aform-server aform-worker --no-pager
