#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
set -a
. ./.env
. ./secrets/ledger.db.env
set +a
unset GOPAY_CONFIG_ENCRYPTION_KEY
exec go run ./cmd/ledger-sla-worker "$@"
