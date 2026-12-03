#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/../.."

mysql_query() {
  docker compose exec -T mysql sh -c 'exec mysql --batch --skip-column-names -uroot -p"$MYSQL_ROOT_PASSWORD" -e "$1"' sh "$1"
}

apply_sql() {
  docker compose exec -T mysql sh -c 'exec mysql -uroot -p"$MYSQL_ROOT_PASSWORD"' < "$1"
}

# init.sql is deliberately repeatable and creates the baseline databases/tables.
apply_sql migrations/init.sql

mysql_query "CREATE TABLE IF NOT EXISTS mpay_system.schema_migrations (
  version VARCHAR(64) NOT NULL PRIMARY KEY,
  checksum CHAR(64) NOT NULL,
  applied_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6)
)"

# Safely adopt databases created by the old one-shot script. If only part of
# the old migration chain exists, stop rather than replaying non-idempotent DDL.
applied_count="$(mysql_query "SELECT COUNT(*) FROM mpay_system.schema_migrations")"
if [[ "$applied_count" == "0" ]]; then
  legacy_count="$(mysql_query "SELECT
    (SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='mpay_system' AND table_name='sys_admin') +
    (SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='mpay_merchant' AND table_name='merchant_api_credential') +
    (SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='mpay_merchant' AND table_name='merchant_api_nonce') +
    (SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='mpay_channel' AND table_name='channel_route_cursor') +
    (SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='mpay_trade' AND table_name='biz_order_request') +
    (SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='mpay_trade' AND table_name='merchant_notify_delivery') +
    (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_trade' AND table_name='pay_attempt_runtime' AND column_name='reservation_rejected') +
    (SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='mpay_channel' AND table_name='channel_provider_trust_key') +
    (SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='mpay_ledger' AND table_name='ledger_account') +
    (SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='mpay_ledger' AND table_name='ledger_entry') +
    (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_ledger' AND table_name='ledger_journal' AND column_name='channel_id') +
    (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_ledger' AND table_name='ledger_journal' AND column_name='provider_trade_no') +
    (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_ledger' AND table_name='ledger_refund' AND column_name='fee_reversed') +
    (SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='mpay_trade' AND table_name='refund_order') +
    (SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='mpay_ledger' AND table_name='ledger_merchant_payout_batch')")"

  if [[ "$legacy_count" == "15" ]]; then
    echo "Adopting fully initialized legacy schema (migrations 002-007)."
    for script in migrations/00[2-7]_*.sql; do
      version="$(basename "$script" .sql)"
      checksum="$(sha256sum "$script" | awk '{print $1}')"
      mysql_query "INSERT INTO mpay_system.schema_migrations(version,checksum) VALUES('$version','$checksum')"
    done
  elif [[ "$legacy_count" != "0" ]]; then
    echo "Refusing partially initialized legacy schema ($legacy_count/15 migration markers present)." >&2
    echo "Back up and repair the schema, or initialize a clean development database." >&2
    exit 1
  fi
fi

for script in migrations/00[2-8]_*.sql; do
  [[ -f "$script" ]] || continue
  version="$(basename "$script" .sql)"
  checksum="$(sha256sum "$script" | awk '{print $1}')"
  applied="$(mysql_query "SELECT checksum FROM mpay_system.schema_migrations WHERE version='$version'")"

  if [[ -n "$applied" ]]; then
    if [[ "$applied" != "$checksum" ]]; then
      echo "Migration $version has changed after being applied; create a new migration instead." >&2
      exit 1
    fi
    echo "Skipping $version (already applied)."
    continue
  fi

  echo "Applying $version..."
  apply_sql "$script"
  mysql_query "INSERT INTO mpay_system.schema_migrations(version,checksum) VALUES('$version','$checksum')"
done
