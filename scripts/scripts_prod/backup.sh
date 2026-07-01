#!/usr/bin/env bash
# backup.sh
set -euo pipefail

PRIVATE_HOST="${PRIVATE_HOST:-group6-aform-prod-psql.private.devopsinstitute.id}"
PRIVATE_USER="${PRIVATE_USER:-ubuntu}"
DB_NAME="${DB_NAME:-aform}"
BUCKET="${BUCKET:-group6-aform-prod-app-bucket}"
PREFIX="${PREFIX:-backup}"
BUCKET_REGION="${BUCKET_REGION:-ap-southeast-3}"
LOCAL_BACKUP_DIR="${LOCAL_BACKUP_DIR:-$HOME/backups}"
SSH_OPTS="-o StrictHostKeyChecking=accept-new"

ts="$(date -u +%Y%m%dT%H%M%SZ)"
file="${DB_NAME}_${ts}.dump"
local_path="${LOCAL_BACKUP_DIR}/${file}"
local_sha="${local_path}.sha256"
s3_key="${PREFIX}/${file}"

mkdir -p "${LOCAL_BACKUP_DIR}"

echo "[backup] creating dump from private ${PRIVATE_HOST}"
ssh ${SSH_OPTS} "${PRIVATE_USER}@${PRIVATE_HOST}" \
  "cd /tmp && sudo -u postgres pg_dump -Fc --no-owner --no-privileges '${DB_NAME}'" \
  > "${local_path}"

echo "[backup] writing checksum"
sha256sum "${local_path}" > "${local_sha}"

echo "[backup] uploading dump to s3://${BUCKET}/${s3_key}"
aws s3 cp "${local_path}" "s3://${BUCKET}/${s3_key}" --region "${BUCKET_REGION}"

echo "[backup] uploading checksum to s3://${BUCKET}/${s3_key}.sha256"
aws s3 cp "${local_sha}" "s3://${BUCKET}/${s3_key}.sha256" --region "${BUCKET_REGION}"

echo "[backup] cleaning up local files"
rm -f "${local_path}" "${local_sha}"

echo "[backup] done"
echo "S3 object: s3://${BUCKET}/${s3_key}"
