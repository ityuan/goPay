#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/../.."

project="${1:-${COMPOSE_PROJECT_NAME:-gopay}}"
compose() {
  docker compose --project-name "$project" "$@"
}

# Native development mode reuses exactly the same migration checks as Docker.
# The caller supplies a private MySQL client option file, never a password argument.
native_mysql() {
  "${GOPAY_DEV_MYSQL_BIN:-mysql}" --defaults-file="$GOPAY_DEV_MYSQL_CONFIG" --protocol=TCP --batch "$@"
}

mysql_query() {
  if [[ -n "${GOPAY_DEV_MYSQL_CONFIG:-}" ]]; then
    native_mysql --skip-column-names -e "$1"
  else
    compose exec -T mysql sh -c 'exec mysql --batch --skip-column-names -uroot -p"$MYSQL_ROOT_PASSWORD" -e "$1"' sh "$1"
  fi
}

apply_sql() {
  if [[ -n "${GOPAY_DEV_MYSQL_CONFIG:-}" ]]; then
    native_mysql < "$1"
  else
    compose exec -T mysql sh -c 'exec mysql -uroot -p"$MYSQL_ROOT_PASSWORD"' < "$1"
  fi
}

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  else
    shasum -a 256 "$1" | awk '{print $1}'
  fi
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
      checksum="$(sha256_file "$script")"
      mysql_query "INSERT INTO mpay_system.schema_migrations(version,checksum) VALUES('$version','$checksum')"
    done
  elif [[ "$legacy_count" != "0" ]]; then
    echo "Refusing partially initialized legacy schema ($legacy_count/15 migration markers present)." >&2
    echo "Back up and repair the schema, or initialize a clean development database." >&2
    exit 1
  fi
fi

for script in migrations/0[0-9][0-9]_*.sql; do
  [[ -f "$script" ]] || continue
  version="$(basename "$script" .sql)"
  checksum="$(sha256_file "$script")"
  applied="$(mysql_query "SELECT checksum FROM mpay_system.schema_migrations WHERE version='$version'")"

  if [[ -n "$applied" ]]; then
    if [[ "$applied" != "$checksum" ]]; then
      echo "Migration $version has changed after being applied; create a new migration instead." >&2
      exit 1
    fi
    echo "Skipping $version (already applied)."
    continue
  fi

  # Do not replay a non-idempotent legacy migration if its DDL exists but
  # its version row is missing (for example, after an interrupted old run).
  marker_count="0"
  case "$version" in
    002_admin) marker_count="$(mysql_query "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='mpay_system' AND table_name='sys_admin'")" ;;
    003_trade) marker_count="$(mysql_query "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='mpay_merchant' AND table_name='merchant_api_nonce'")" ;;
    004_reliability_ledger) marker_count="$(mysql_query "SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_trade' AND table_name='pay_attempt_runtime' AND column_name='reservation_rejected'")" ;;
    005_ledger_journal) marker_count="$(mysql_query "SELECT
      (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_ledger' AND table_name='ledger_journal' AND column_name='channel_id') +
      (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_ledger' AND table_name='ledger_journal' AND column_name='provider_trade_no') +
      (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_ledger' AND table_name='ledger_refund' AND column_name='fee_reversed')")" ;;
    006_refunds) marker_count="$(mysql_query "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='mpay_trade' AND table_name='refund_order'")" ;;
    007_merchant_payout) marker_count="$(mysql_query "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='mpay_ledger' AND table_name='ledger_merchant_payout_batch'")" ;;
    008_ledger_identity_and_payout_reference|009_refund_idempotency|010_refund_idempotency_lock) : ;; # These migrations are explicitly resumable.
    011_outbox_reliability) marker_count="$(mysql_query "SELECT
      (SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='mpay_trade' AND table_name='outbox_retry_detail') +
      (SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='mpay_trade' AND table_name='outbox_dead_letter')")" ;;
    012_refund_worker_lease) : ;; # This migration is explicitly resumable.
    013_statement_reconciliation_reliability|014_reconciliation_exception_workflow|015_ledger_adjustment_workflow|016_reconciliation_sla_evidence_and_adjustment_integrity|017_production_financial_controls) : ;; # These migrations are explicitly resumable.
  esac
  if [[ "$marker_count" != "0" ]]; then
    echo "Migration $version has unrecorded schema changes; refusing to replay it." >&2
    echo "Inspect the schema and migration file, then repair the migration record manually." >&2
    exit 1
  fi

  echo "Applying $version..."
  apply_sql "$script"
  mysql_query "INSERT INTO mpay_system.schema_migrations(version,checksum) VALUES('$version','$checksum')"
done
