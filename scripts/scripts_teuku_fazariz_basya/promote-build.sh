#!/bin/bash
# promote-build.sh — promote a versioned build from one env prefix to the next,
# rewriting the version's env suffix and updating the destination's "latest" pointer.
#
# Runs from anywhere with AWS credentials that allow s3:GetObject + s3:PutObject
# on group6-aform-artifacts-bucket (e.g. your laptop, or a CI step).
#
# Usage:
#   ./promote-build.sh <src-version> <from-env> <to-env> [<dst-version>]
#
# If <dst-version> is omitted, it's derived by stripping the existing env suffix
# from <src-version> and appending the suffix matching <to-env>:
#   dev     → -dev
#   staging → -stag
#   prod    → -prod
#
# Examples:
#   ./promote-build.sh v0.3.1-dev  dev     staging          # → v0.3.1-stag in staging/
#   ./promote-build.sh v0.3.1-stag staging prod             # → v0.3.1-prod in prod/
#   ./promote-build.sh v0.3.1-dev  dev     prod  v0.3.1-rc1 # explicit override
set -euo pipefail

BUCKET="group6-aform-artifacts-bucket"
AWS_REGION="ap-southeast-3"

SRC_VERSION="${1:?usage: $0 <src-version> <from-env> <to-env> [<dst-version>]}"
FROM="${2:?usage: $0 <src-version> <from-env> <to-env> [<dst-version>]}"
TO="${3:?usage: $0 <src-version> <from-env> <to-env> [<dst-version>]}"
DST_VERSION="${4:-}"

if [ "$FROM" = "$TO" ]; then
  echo "ERROR: source ($FROM) and target ($TO) are the same env. Aborting." >&2
  exit 1
fi

if [ -z "$DST_VERSION" ]; then
  case "$TO" in
    dev)     SUFFIX=dev ;;
    staging) SUFFIX=stag ;;
    prod)    SUFFIX=prod ;;
    *)
      echo "ERROR: unknown to-env '$TO' (expected dev/staging/prod)" >&2
      exit 1
      ;;
  esac
  BASE="${SRC_VERSION%-*}"
  DST_VERSION="${BASE}-${SUFFIX}"
fi

SRC="s3://$BUCKET/$FROM/$SRC_VERSION/"
DST="s3://$BUCKET/$TO/$DST_VERSION/"

echo "[promote] $SRC -> $DST"
aws s3 cp --recursive --region "$AWS_REGION" "$SRC" "$DST"

echo "[promote] updating $TO/latest"
aws s3 cp --recursive --region "$AWS_REGION" "$DST" "s3://$BUCKET/$TO/latest/"

echo "[promote] done. Promoted version: $DST_VERSION"
echo "[promote] Deploy with: ssh ubuntu@group6-aform-${TO}.devopsinstitute.id 'sudo /opt/aform/deploy.sh ${DST_VERSION}'"
