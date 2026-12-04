#!/usr/bin/env bash
set -euo pipefail
umask 077
mkdir -p secrets
for name in internal jwt merchant channel execution cashier worker ledger trade storage-runtime; do
  if [ ! -e "secrets/$name.key" ]; then
    (set -C; openssl rand 32 > "secrets/$name.key")
  fi
  chmod 600 "secrets/$name.key"
done
printf 'Local key files ready. Back up encryption keys securely; do not regenerate them.\n'
