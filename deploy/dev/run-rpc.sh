#!/usr/bin/env bash
set -euo pipefail
case "${1:-}" in system|merchant|channel|trade|ledger) name="$1";; *) echo "usage: $0 system|merchant|channel|trade|ledger [flags]" >&2; exit 2;; esac
shift
set -a
. "secrets/$name.db.env"
set +a
exec go run "./cmd/$name-rpc" "$@"
