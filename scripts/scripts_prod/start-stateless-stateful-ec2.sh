#!/usr/bin/env bash
# start-stateless-stateful-ec2.sh
# Starts only the Group6-aform stateless and stateful EC2 instances
# (all envs: dev, staging, prod).
set -euo pipefail

REGION="${REGION:-ap-southeast-3}"
# EC2 Values= is OR, so this matches either pattern.
NAME_PATTERNS="${NAME_PATTERNS:-Group6-aform-*-stateless-ec2,Group6-aform-*-stateful-ec2}"

echo "[start-app] region=${REGION} patterns=${NAME_PATTERNS}"

IDS=$(aws ec2 describe-instances \
  --region "${REGION}" \
  --filters \
    "Name=tag:Name,Values=${NAME_PATTERNS}" \
    "Name=instance-state-name,Values=stopped,stopping" \
  --query "Reservations[*].Instances[*].InstanceId" \
  --output text)

if [ -z "${IDS}" ]; then
  echo "[start-app] nothing to start"
  exit 0
fi

echo "[start-app] starting: ${IDS}"
aws ec2 start-instances --region "${REGION}" --instance-ids ${IDS} >/dev/null

aws ec2 describe-instances \
  --region "${REGION}" \
  --instance-ids ${IDS} \
  --query "Reservations[*].Instances[*].[Tags[?Key=='Name']|[0].Value,InstanceId,State.Name,PublicIpAddress]" \
  --output table
