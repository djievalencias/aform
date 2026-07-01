# deploy.sh
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"

SERVER="${SERVER:-ubuntu@group6-aform-prod.devopsinstitute.id}"
KEY="$HOME/.ssh/Group6-aform-prod.pem"

echo "Build the binaries"
GOOS=linux GOARCH=arm64 go build -o "${REPO_ROOT}/bin/server" "${REPO_ROOT}/cmd/server"
GOOS=linux GOARCH=arm64 go build -o "${REPO_ROOT}/bin/worker" "${REPO_ROOT}/cmd/worker"
GOOS=linux GOARCH=arm64 go build -o "${REPO_ROOT}/bin/seed"   "${REPO_ROOT}/cmd/seed"

echo "Transferring files"
rsync -avz -e "ssh -i ${KEY}" --rsync-path="sudo rsync" \
  "${REPO_ROOT}/bin" \
  "${REPO_ROOT}/migrations" \
  "${REPO_ROOT}/static" \
  "${REPO_ROOT}/templates" \
  "${REPO_ROOT}/scripts" \
  "${SERVER}:/opt/aform/"

echo "Files deployed"

ssh -i $KEY $SERVER "sudo useradd --system --home /opt/aform --shell /usr/sbin/nologin aform || true"
ssh -i $KEY $SERVER "sudo chown -R aform:aform /opt/aform"
