#!/usr/bin/env bash
# Smoke tests use an isolated temporary checkout; no real DB or processes.
set -euo pipefail
root="$(cd "$(dirname "$0")/../.." && pwd -P)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
cp "$root/dev.sh" "$tmp/dev.sh"
if bash "$tmp/dev.sh" invalid >"$tmp/invalid.log" 2>&1; then
  echo "invalid launcher argument accepted" >&2; exit 1
fi
if bash "$tmp/dev.sh" status >"$tmp/status.log" 2>&1; then
  echo "empty launcher reported all services running" >&2; exit 1
fi
grep -q '0/13 processes running' "$tmp/status.log"
bash "$tmp/dev.sh" stop
test ! -d "$tmp/.gopay-dev/lock"
mkdir -p "$tmp/.gopay-dev/lock"
if bash "$tmp/dev.sh" stop >/dev/null 2>&1; then
  echo "concurrent launcher lock bypassed" >&2; exit 1
fi
echo "launcher status, stop, invalid argument and locking passed"
