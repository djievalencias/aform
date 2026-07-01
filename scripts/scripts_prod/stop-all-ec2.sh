#!/usr/bin/env bash
# stop-all-ec2.sh
# Stops every running Group6-aform EC2 instance (no exclusions).
set -euo pipefail

REGION="${REGION:-ap-southeast-3}"
NAME_PATTERN="${NAME_PATTERN:-Group6-aform-*}"

echo "[stop-all] region=${REGION} pattern=${NAME_PATTERN}"

IDS=$(aws ec2 describe-instances \
  --region "${REGION}" \
  --filters \
    "Name=tag:Name,Values=${NAME_PATTERN}" \
    "Name=instance-state-name,Values=pending,running,stopping" \
  --query "Reservations[*].Instances[*].InstanceId" \
  --output text)

if [ -z "${IDS}" ]; then
  echo "[stop-all] nothing to stop"
  exit 0
fi

echo "[stop-all] stopping: ${IDS}"
aws ec2 stop-instances --region "${REGION}" --instance-ids ${IDS} >/dev/null

aws ec2 describe-instances \
  --region "${REGION}" \
  --instance-ids ${IDS} \
  --query "Reservations[*].Instances[*].[Tags[?Key=='Name']|[0].Value,InstanceId,State.Name]" \
  --output table
