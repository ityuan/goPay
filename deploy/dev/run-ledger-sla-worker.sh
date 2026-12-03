#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
set -a
. ./.env
. ./secrets/ledger.db.env
set +a
exec go run ./cmd/ledger-sla-worker "$@"
