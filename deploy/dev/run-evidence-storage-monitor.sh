#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
set -a
. ./.env
set +a
exec go run ./cmd/evidence-storage-monitor "$@"
