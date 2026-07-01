#!/bin/bash
set -euo pipefail

GO_VERSION="go1.25.0"
APP_DIR="/opt/aform"
EC2_USER="ubuntu"
PUBLIC_EC2_HOST="16.78.73.112"
PUBLIC_EC2_SSH_KEY="/Users/djievalenciasantoso/Downloads/Group3-fintrack-valen-keypair.pem"
PRIVATE_EC2_SSH_KEY="/Users/djievalenciasantoso/Downloads/Group3-fintrack-valen-private-keypair.pem"
REPO_URL="git@bitbucket.org:academytools/aform-group6.git"

if ! command -v go >/dev/null 2>&1 || [ "$(go version 2>/dev/null | awk '{print $3}')" != "$GO_VERSION" ]; then
  cd /tmp
  curl -fsSL -O https://go.dev/dl/${GO_VERSION}.linux-arm64.tar.gz
  sudo rm -rf /usr/local/go
  sudo tar -C /usr/local -xzf ${GO_VERSION}.linux-arm64.tar.gz
  export PATH=$PATH:/usr/local/go/bin
fi

if ! command -v git >/dev/null 2>&1; then
  sudo apt-get update -qq
  sudo DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends git
fi

sudo mkdir -p "$APP_DIR"
sudo chown -R "$USER:$(id -gn)" "$APP_DIR"
cd "$APP_DIR"

if [ ! -d "$APP_DIR/.git" ]; then
  git clone "$REPO_URL" "$APP_DIR" \
    --config core.sshCommand="ssh -i ~/.ssh/id_ed25519 -o StrictHostKeyChecking=no"
else
  git pull
fi

go mod download
go build -o ./bin/ ./cmd/server ./cmd/worker ./cmd/seed

scp -i "$PUBLIC_EC2_SSH_KEY" -o StrictHostKeyChecking=no \
  bin/server bin/worker bin/seed "$PRIVATE_EC2_SSH_KEY" \
  "$EC2_USER@$PUBLIC_EC2_HOST:/tmp/"

ssh -i "$PUBLIC_EC2_SSH_KEY" -o StrictHostKeyChecking=no "$EC2_USER@$PUBLIC_EC2_HOST" \
  "mkdir -p ~/.ssh && mv /tmp/$(basename "$PRIVATE_EC2_SSH_KEY") ~/.ssh/id_rsa && chmod 400 ~/.ssh/id_rsa"

echo "Build and transfer done."
