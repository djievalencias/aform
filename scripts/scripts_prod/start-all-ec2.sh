#!/usr/bin/env bash
# start-all-ec2.sh
# Starts every stopped Group6-aform EC2 instance (no exclusions).
set -euo pipefail

REGION="${REGION:-ap-southeast-3}"
NAME_PATTERN="${NAME_PATTERN:-Group6-aform-*}"

echo "[start-all] region=${REGION} pattern=${NAME_PATTERN}"

IDS=$(aws ec2 describe-instances \
  --region "${REGION}" \
  --filters \
    "Name=tag:Name,Values=${NAME_PATTERN}" \
    "Name=instance-state-name,Values=stopped,stopping" \
  --query "Reservations[*].Instances[*].InstanceId" \
  --output text)

if [ -z "${IDS}" ]; then
  echo "[start-all] nothing to start"
  exit 0
fi

echo "[start-all] starting: ${IDS}"
aws ec2 start-instances --region "${REGION}" --instance-ids ${IDS} >/dev/null

aws ec2 describe-instances \
  --region "${REGION}" \
  --instance-ids ${IDS} \
  --query "Reservations[*].Instances[*].[Tags[?Key=='Name']|[0].Value,InstanceId,State.Name,PublicIpAddress]" \
  --output table
