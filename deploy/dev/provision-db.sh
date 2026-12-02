#!/usr/bin/env bash
# Local development only. Creates one schema-scoped service account per RPC.
# The generated credentials are never committed or printed.
set -euo pipefail
umask 077
mkdir -p secrets
for name in system merchant channel trade; do
  path="secrets/$name.db.env"
  if [ ! -e "$path" ]; then
    password="$(openssl rand -hex 24)"
    (set -C; printf 'DB_HOST=127.0.0.1\nDB_PORT=3306\nDB_USERNAME=mpay_%s_rpc\nDB_PASSWORD=%s\n' "$name" "$password" > "$path")
  fi
  chmod 600 "$path"
  (
    . "$path"
    [[ "$DB_USERNAME" == "mpay_${name}_rpc" && "$DB_PASSWORD" =~ ^[a-f0-9]{48}$ ]]
    printf "CREATE USER IF NOT EXISTS '%s'@'%%' IDENTIFIED BY '%s'; GRANT SELECT,INSERT,UPDATE,DELETE ON mpay_%s.* TO '%s'@'%%';\n" "$DB_USERNAME" "$DB_PASSWORD" "$name" "$DB_USERNAME" |
      docker compose exec -T mysql sh -c 'exec mysql -uroot -p"$MYSQL_ROOT_PASSWORD"'
  )
done
