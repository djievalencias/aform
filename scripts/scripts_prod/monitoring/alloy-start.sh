#!/bin/bash
set -e

# Fetch Grafana stack endpoint URLs from AWS Secrets Manager.
# The stack runs in-VPC with no auth, so we only need URLs.
SECRET=$(aws secretsmanager get-secret-value \
  --secret-id group6-aform/grafana \
  --region ap-southeast-3 \
  --query SecretString \
  --output text)

if [ -z "$SECRET" ]; then
  echo "ERROR: Failed to fetch secret from AWS Secrets Manager"
  exit 1
fi

# Strip leading/trailing whitespace — secrets edited by hand sometimes pick
# up stray spaces, which silently break URL parsing.
get() { echo "$SECRET" | jq -r --arg k "$1" '.[$k]' | tr -d '[:space:]'; }

export GRAFANA_METRICS_URL=$(get 'METRICS_URL')
export GRAFANA_LOGS_URL=$(get 'LOGS_URL')
export GRAFANA_TRACES_URL=$(get 'TRACES_URL')

exec /usr/bin/alloy run /etc/alloy/config.alloy
