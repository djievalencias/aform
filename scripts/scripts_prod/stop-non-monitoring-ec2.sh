#!/usr/bin/env bash
# stop-non-monitoring-ec2.sh
# Stops all Group6-aform EC2 instances EXCEPT monitoring (grafana).
set -euo pipefail

REGION="${REGION:-ap-southeast-3}"
NAME_PATTERN="${NAME_PATTERN:-Group6-aform-*}"
# Space-separated list of Name-tag substrings to keep running.
MONITORING_KEEP="${MONITORING_KEEP:-grafana}"

echo "[stop-non-mon] region=${REGION} pattern=${NAME_PATTERN} keep=${MONITORING_KEEP}"

# Pull "<Name>\t<InstanceId>" rows so we can filter on the Name tag.
ROWS=$(aws ec2 describe-instances \
  --region "${REGION}" \
  --filters \
    "Name=tag:Name,Values=${NAME_PATTERN}" \
    "Name=instance-state-name,Values=pending,running,stopping" \
  --query "Reservations[*].Instances[*].[Tags[?Key=='Name']|[0].Value,InstanceId]" \
  --output text)

if [ -z "${ROWS}" ]; then
  echo "[stop-non-mon] nothing to stop"
  exit 0
fi

IDS=""
while IFS=$'\t' read -r name id; do
  [ -z "${id}" ] && continue
  keep=false
  for needle in ${MONITORING_KEEP}; do
    case "${name}" in
      *"${needle}"*) keep=true; break ;;
    esac
  done
  if ${keep}; then
    echo "[stop-non-mon] keep ${name} (${id})"
  else
    IDS="${IDS} ${id}"
  fi
done <<< "${ROWS}"

IDS="$(echo "${IDS}" | xargs || true)"
if [ -z "${IDS}" ]; then
  echo "[stop-non-mon] nothing to stop after keep-filter"
  exit 0
fi

echo "[stop-non-mon] stopping: ${IDS}"
aws ec2 stop-instances --region "${REGION}" --instance-ids ${IDS} >/dev/null

aws ec2 describe-instances \
  --region "${REGION}" \
  --instance-ids ${IDS} \
  --query "Reservations[*].Instances[*].[Tags[?Key=='Name']|[0].Value,InstanceId,State.Name]" \
  --output table
