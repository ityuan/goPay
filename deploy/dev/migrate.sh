#!/usr/bin/env bash
set -euo pipefail
for script in migrations/init.sql migrations/002_admin.sql migrations/003_trade.sql migrations/004_reliability_ledger.sql migrations/005_ledger_journal.sql migrations/006_refunds.sql migrations/007_merchant_payout.sql; do
  docker compose exec -T mysql sh -c 'exec mysql -uroot -p"$MYSQL_ROOT_PASSWORD"' < "$script"
done
