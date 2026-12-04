#!/usr/bin/env bash
set -euo pipefail
case "${1:-}" in system|merchant|channel|trade|ledger) name="$1";; *) echo "usage: $0 system|merchant|channel|trade|ledger [flags]" >&2; exit 2;; esac
shift
cd "$(dirname "$0")/../.."
set -a
if [[ "$name" == system ]]; then
  . ./.env
else
  unset GOPAY_CONFIG_ENCRYPTION_KEY
fi
. "secrets/$name.db.env"
set +a
exec go run "./cmd/$name-rpc" "$@"
