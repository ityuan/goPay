#!/usr/bin/env bash
set -euo pipefail
for script in migrations/init.sql migrations/002_admin.sql; do
  docker compose exec -T mysql sh -c 'exec mysql -uroot -p"$MYSQL_ROOT_PASSWORD"' < "$script"
done
