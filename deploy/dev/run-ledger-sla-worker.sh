#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
set -a
. ./secrets/ledger.db.env
if [[ -f ./.env ]]; then . ./.env; fi
set +a
exec go run ./cmd/ledger-sla-worker "$@"
