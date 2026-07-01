#!/usr/bin/env bash
# restore.sh
set -euo pipefail

PRIVATE_HOST="${PRIVATE_HOST:-group6-aform-prod-psql.private.devopsinstitute.id}"
PRIVATE_USER="${PRIVATE_USER:-ubuntu}"
DB_NAME="${DB_NAME:-aform}"
DB_OWNER="${DB_OWNER:-aform_psql}"
BUCKET="${BUCKET:-group6-aform-prod-app-bucket}"
PREFIX="${PREFIX:-backup}"
BUCKET_REGION="${BUCKET_REGION:-ap-southeast-3}"
LOCAL_BACKUP_DIR="${LOCAL_BACKUP_DIR:-$HOME/backups}"
REDIS_HOST="${REDIS_HOST:-group6-aform-prod-redis.private.devopsinstitute.id}"

AWS_SECRET_REGION="${AWS_SECRET_REGION:-ap-southeast-3}"
CACHE_SECRET_NAME="${CACHE_SECRET_NAME:-group6-aform-prod/redis}"
REDIS_PASSWORD="${REDIS_PASSWORD:-$(aws secretsmanager get-secret-value \
  --secret-id "$CACHE_SECRET_NAME" --region "$AWS_SECRET_REGION" \
  --query SecretString --output text | jq -r '.password')}"
SSH_OPTS="-o StrictHostKeyChecking=accept-new"
REQUESTED_KEY="${1:-latest}"

mkdir -p "${LOCAL_BACKUP_DIR}"

SERVICES_STOPPED="false"
cleanup() {
  if [ "${SERVICES_STOPPED}" = "true" ]; then
    echo "[restore] ensuring app services are running"
    sudo systemctl start aform-server aform-worker || true
  fi
}
trap cleanup EXIT

if [ "${REQUESTED_KEY}" = "latest" ]; then
  KEY="$(aws s3api list-objects-v2 \
    --bucket "${BUCKET}" \
    --prefix "${PREFIX}/${DB_NAME}_" \
    --query "reverse(sort_by(Contents[?ends_with(Key, '.dump')], &LastModified))[0].Key" \
    --output text \
    --region "${BUCKET_REGION}")"

  if [ -z "${KEY}" ] || [ "${KEY}" = "None" ]; then
    echo "ERROR: no backup dump found in s3://${BUCKET}/${PREFIX}/"
    exit 1
  fi
else
  KEY="${REQUESTED_KEY}"
fi

if [[ "${KEY}" == *.sha256 ]]; then
  KEY="${KEY%.sha256}"
fi

case "${KEY}" in
  ${PREFIX}/*) ;;
  *)
    echo "ERROR: key must be under prefix ${PREFIX}/"
    exit 1
    ;;
esac

file="$(basename "${KEY}")"
local_path="${LOCAL_BACKUP_DIR}/${file}"
local_sha="${local_path}.sha256"

echo "[restore] downloading s3://${BUCKET}/${KEY}"
aws s3 cp "s3://${BUCKET}/${KEY}" "${local_path}" \
  --region "${BUCKET_REGION}" --no-progress

if aws s3 ls "s3://${BUCKET}/${KEY}.sha256" --region "${BUCKET_REGION}" >/dev/null 2>&1; then
  echo "[restore] verifying checksum"
  aws s3 cp "s3://${BUCKET}/${KEY}.sha256" "${local_sha}" \
    --region "${BUCKET_REGION}" --no-progress
  (cd "${LOCAL_BACKUP_DIR}" && sha256sum -c "$(basename "${local_sha}")")
else
  echo "ERROR: checksum file missing: s3://${BUCKET}/${KEY}.sha256"
  exit 1
fi

echo "[restore] stopping app services on public"
sudo systemctl stop aform-server aform-worker
SERVICES_STOPPED="true"

echo "[restore] copying dump to private"
scp ${SSH_OPTS} "${local_path}" "${PRIVATE_USER}@${PRIVATE_HOST}:/tmp/${file}"

echo "[restore] restoring PostgreSQL on private"
ssh ${SSH_OPTS} "${PRIVATE_USER}@${PRIVATE_HOST}" "bash -s" <<EOF
set -euo pipefail

DUMP_FILE="/tmp/${file}"
DB_NAME="${DB_NAME}"
DB_OWNER="${DB_OWNER}"

sudo -u postgres bash -c "cd /tmp && psql -v ON_ERROR_STOP=1" <<SQL
SELECT pg_terminate_backend(pid)
FROM pg_stat_activity
WHERE datname = '\${DB_NAME}' AND pid <> pg_backend_pid();
DROP DATABASE IF EXISTS \${DB_NAME};
CREATE DATABASE \${DB_NAME} OWNER \${DB_OWNER};
SQL

sudo -u postgres pg_restore \
  --no-owner --no-privileges --clean --if-exists \
  -d "\${DB_NAME}" "\${DUMP_FILE}"

sudo -u postgres bash -c "cd /tmp && psql -d ${DB_NAME} -c 'GRANT ALL PRIVILEGES ON ALL TABLES IN SCHEMA public TO ${DB_OWNER};'"
sudo -u postgres bash -c "cd /tmp && psql -d ${DB_NAME} -c 'GRANT ALL PRIVILEGES ON ALL SEQUENCES IN SCHEMA public TO ${DB_OWNER};'"
sudo -u postgres bash -c "cd /tmp && psql -d ${DB_NAME} -c 'GRANT ALL ON SCHEMA public TO ${DB_OWNER};'"

rm -f "\${DUMP_FILE}"
echo "[restore] PostgreSQL restored"
EOF

echo "[restore] flushing Redis sessions on private"
ssh ${SSH_OPTS} "${PRIVATE_USER}@${PRIVATE_HOST}" "bash -s" <<EOF
set -euo pipefail

redis-cli \
  -h "${REDIS_HOST}" \
  -p 6380 \
  --tls \
  --cacert /etc/ssl/aform/ca.crt \
  -a "${REDIS_PASSWORD}" \
  FLUSHDB

echo "[restore] Redis sessions flushed"
EOF

echo "[restore] cleaning up local files"
rm -f "${local_path}" "${local_sha}"

echo "[restore] starting app services on public"
sudo systemctl start aform-server aform-worker
SERVICES_STOPPED="false"

echo "[restore] done"
echo "Restored from: s3://${BUCKET}/${KEY}"
