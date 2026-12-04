#!/usr/bin/env bash
# GoPay local development on macOS / ServBay. Compatible with Bash 3.2.
set -euo pipefail
umask 077
ROOT="$(cd "$(dirname "$0")" && pwd -P)"
cd "$ROOT"
STATE="$ROOT/.gopay-dev"
LOG="$STATE/logs"
BIN="$ROOT/bin/dev"
CONFIG="$ROOT/.env.servbay"
export PATH="/Applications/ServBay/bin:$PATH"
SERVICES=(system-rpc merchant-rpc channel-rpc ledger-rpc trade-rpc admin-api payment-api worker ledger-settlement-worker ledger-sla-worker ledger-eod evidence-storage-monitor web)
PORTS=(9101 9102 9103 9113 9105 9104 9114 8080 8081 9091 9092 5173)
LOCK="$STATE/lock"
ROOT_CNF=""
ROLLBACK=0

say(){ printf '%s\n' "$*"; }
die(){ printf 'ERROR: %s\n' "$*" >&2; exit 1; }
need(){ command -v "$1" >/dev/null 2>&1 || die "Missing $1. Check ServBay command-line tools/PATH."; }
ports_for(){
  case "$1" in
    system-rpc) echo 9101;; merchant-rpc) echo 9102;;
    channel-rpc) echo "9103 9113";; ledger-rpc) echo 9105;;
    trade-rpc) echo "9104 9114";; admin-api) echo 8080;;
    payment-api) echo 8081;; ledger-sla-worker) echo 9091;;
    evidence-storage-monitor) echo 9092;; web) echo 5173;;
  esac
}
health_path(){
  case "$1" in
    admin-api|payment-api) echo /health/live;;
    ledger-sla-worker) echo /healthz;;
    evidence-storage-monitor) echo /healthz;;
    web) echo /;;
  esac
}
pid_of(){
  [[ -f "$STATE/$1.pid" ]] || return 1
  local p stamp actual cmd procstate
  p="$(sed -n '1p' "$STATE/$1.pid")"
  stamp="$(sed -n '2p' "$STATE/$1.pid")"
  [[ "$p" =~ ^[0-9]+$ && "$p" -gt 1 && -n "$stamp" ]] || return 1
  kill -0 "$p" 2>/dev/null || return 1
  actual="$(ps -p "$p" -o lstart= 2>/dev/null)" || return 1
  [[ "$stamp" == "$actual" ]] || return 1
  procstate="$(ps -p "$p" -o stat= 2>/dev/null)" || return 1
  [[ "$procstate" != *Z* ]] || return 1
  cmd="$(ps -ww -p "$p" -o command= 2>/dev/null)" || return 1
  case "$1" in
    web) [[ "$cmd" == *"$ROOT/web/node_modules/vite/bin/vite.js"* ]] || return 1;;
    *) [[ "$cmd" == *"$BIN/$1"* ]] || return 1;;
  esac
  printf '%s\n' "$p"
}
owns_ports(){
  local name="$1" pid="$2" port
  for port in $(ports_for "$name"); do
    lsof -nP -a -p "$pid" -iTCP:"$port" -sTCP:LISTEN -t >/dev/null 2>&1 || return 1
  done
}
http_ready(){
  local path port
  path="$(health_path "$1")"
  [[ -n "$path" ]] || return 0
  port="$(ports_for "$1")"
  curl --noproxy '*' -fsS --max-time 2 "http://127.0.0.1:$port$path" >/dev/null 2>&1
}
stop_one(){
  local name="$1" p i
  if ! p="$(pid_of "$name")"; then
    rm -f "$STATE/$name.pid"
    return 0
  fi
  say "Stopping $name (PID $p)"
  kill -TERM "$p" 2>/dev/null || true
  for ((i=0;i<65;i++)); do
    if ! pid_of "$name" >/dev/null; then
      rm -f "$STATE/$name.pid"; return 0
    fi
    sleep 1
  done
  say "Still running: $name. Not forcing SIGKILL; inspect $LOG/$name.log." >&2
  return 1
}
stop_all(){
  local i
  # Stop callers/workers first. If one cannot stop, preserve its dependencies.
  for ((i=${#SERVICES[@]}-1;i>=0;i--)); do
    stop_one "${SERVICES[$i]}" || return 1
  done
}
cleanup(){
  local rc=$?
  trap - EXIT INT TERM
  if [[ "$ROLLBACK" == 1 ]]; then
    say "Startup failed; stopping only processes launched by this checkout." >&2
    stop_all || true
  fi
  [[ -z "$ROOT_CNF" ]] || rm -f "$ROOT_CNF"
  rm -f "$LOCK/pid"
  rmdir "$LOCK" 2>/dev/null || true
  exit "$rc"
}
lock(){
  mkdir -p "$STATE" "$LOG"
  mkdir "$LOCK" 2>/dev/null || die "Another start/stop is active, or stale lock: $LOCK (verify its PID before removing)."
  trap cleanup EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM
  printf '%s\n' "$$" > "$LOCK/pid"
}
status_all(){
  local name p running=0 bad=0
  printf '%-28s %-10s %s\n' SERVICE PID STATUS
  for name in "${SERVICES[@]}"; do
    if p="$(pid_of "$name")"; then
      running=$((running+1))
      if owns_ports "$name" "$p" && http_ready "$name"; then
        printf '%-28s %-10s %s\n' "$name" "$p" RUNNING
      else
        printf '%-28s %-10s %s\n' "$name" "$p" UNREADY
        bad=1
      fi
    else
      printf '%-28s %-10s %s\n' "$name" '-' STOPPED
      bad=1
    fi
  done
  say "$running/${#SERVICES[@]} processes running; logs: $LOG"
  [[ "$bad" == 0 ]]
}
load_config(){
  if [[ ! -f "$CONFIG" ]]; then
    cp "$ROOT/deploy/dev/servbay.env.example" "$CONFIG"
    chmod 600 "$CONFIG"
    die "Created .env.servbay; fill local MinIO credentials and check MySQL/ClamAV, then run start again."
  fi
  # Trusted local shell configuration; never source downloaded or untrusted files.
  set -a
  . "$CONFIG"
  set +a
  export DB_HOST=127.0.0.1
  export DB_PORT="${DB_PORT:-3306}"
  [[ "$DB_PORT" =~ ^[0-9]{1,5}$ && "$DB_PORT" -ge 1 && "$DB_PORT" -le 65535 ]] || die "Invalid DB_PORT"
  export GOPAY_METRICS_ADDR=127.0.0.1:9091
  export GOPAY_EVIDENCE_METRICS_ADDR=127.0.0.1:9092
  export GOPAY_ALERT_WEBHOOK_URL="" GOPAY_ALERT_WEBHOOK_SECRET=""
  [[ -n "${GOPAY_S3_ACCESS_KEY:-}" && -n "${GOPAY_S3_SECRET_KEY:-}" ]] || die "Fill local MinIO credentials in .env.servbay"
  [[ -n "${GOPAY_S3_BUCKET:-}" && -n "${GOPAY_S3_BACKUP_BUCKET:-}" && "$GOPAY_S3_BUCKET" != "$GOPAY_S3_BACKUP_BUCKET" ]] || die "Configure distinct local primary/backup buckets"
  export GOPAY_S3_BACKUP_ENDPOINT="${GOPAY_S3_BACKUP_ENDPOINT:-$GOPAY_S3_ENDPOINT}"
  export GOPAY_CLAMAV_ADDR="${GOPAY_CLAMAV_ADDR:-127.0.0.1:3310}"
  # Require loopback endpoints: this launcher is not a production deployment tool.
  local endpoint
  for endpoint in "$GOPAY_S3_ENDPOINT" "$GOPAY_S3_BACKUP_ENDPOINT" "$GOPAY_CLAMAV_ADDR"; do
    [[ "$endpoint" =~ ^127\.0\.0\.1:([0-9]{1,5})$ ]] || die "Use local 127.0.0.1:PORT endpoints (no URL scheme)"
    nc -z -w 2 127.0.0.1 "${BASH_REMATCH[1]}" >/dev/null 2>&1 || die "Local dependency not listening: $endpoint"
  done
  nc -z -w 2 127.0.0.1 "$DB_PORT" >/dev/null 2>&1 || die "Start MySQL in ServBay first (127.0.0.1:$DB_PORT)"
}
mysql_root(){
  "$MYSQL_BIN" --defaults-file="$ROOT_CNF" --protocol=TCP --batch --skip-column-names "$@"
}
prepare_db(){
  local password version name file user pass escaped
  # A private temporary option file avoids passwords in the MySQL command line.
  password="${GOPAY_DEV_ROOT_PASSWORD:-}"
  if [[ -z "$password" ]]; then
    [[ -t 0 ]] || die "Interactive MySQL root password required (or set GOPAY_DEV_ROOT_PASSWORD locally)"
    read -r -s -p "ServBay MySQL root password: " password
    printf '\n'
  fi
  [[ "$password" != *$'\n'* && "$password" != *$'\r'* ]] || die "Invalid MySQL password: newline"
  escaped="${password//\\/\\\\}"
  escaped="${escaped//\"/\\\"}"
  ROOT_CNF="$(mktemp "$STATE/mysql.XXXXXX")"
  chmod 600 "$ROOT_CNF"
  printf '[client]\nhost=127.0.0.1\nport=%s\nuser=root\npassword="%s"\n' "$DB_PORT" "$escaped" > "$ROOT_CNF"
  unset password escaped GOPAY_DEV_ROOT_PASSWORD DB_ROOT_PASSWORD MYSQL_PWD
  version="$(mysql_root -e 'SELECT VERSION()')" || die "MySQL authentication failed"
  case "$version" in
    8.0.*|8.4.*) [[ "$version" != *MariaDB* ]] || die "MySQL required, not MariaDB";;
    *) die "Use MySQL 8.0 or 8.4; repository CI uses 8.0.46 (found $version)";;
  esac
  say "MySQL $version: running checked migrations"
  GOPAY_DEV_MYSQL_CONFIG="$ROOT_CNF" GOPAY_DEV_MYSQL_BIN="$MYSQL_BIN" bash deploy/dev/migrate.sh
  mkdir -p secrets
  for name in system merchant channel trade ledger; do
    file="secrets/$name.db.env"
    user="mpay_${name}_rpc"
    if [[ ! -e "$file" ]]; then
      pass="$(openssl rand -hex 24)"
      (set -C; printf 'DB_HOST=127.0.0.1\nDB_PORT=%s\nDB_USERNAME=%s\nDB_PASSWORD=%s\n' "$DB_PORT" "$user" "$pass" > "$file")
    fi
    chmod 600 "$file"
    # Existing generated credentials are reused; never reset an existing MySQL user.
    (
      . "$file"
      [[ "$DB_HOST" == 127.0.0.1 && "$DB_PORT" =~ ^[0-9]+$ && "$DB_USERNAME" == "$user" && "$DB_PASSWORD" =~ ^[a-f0-9]{48}$ ]] || die "Invalid $file; review existing local credentials"
      printf "CREATE USER IF NOT EXISTS '%s'@'127.0.0.1' IDENTIFIED BY '%s';\nGRANT SELECT,INSERT,UPDATE,DELETE ON mpay_%s.* TO '%s'@'127.0.0.1';\n" "$user" "$DB_PASSWORD" "$name" "$user" | mysql_root
      # Verify the actual application credentials instead of silently resetting them.
      MYSQL_PWD="$DB_PASSWORD" "$MYSQL_BIN" --no-defaults --protocol=TCP -h127.0.0.1 -P"$DEV_DB_PORT" -u"$user" "mpay_$name" -e 'SELECT 1' >/dev/null || die "Cannot authenticate $user; inspect $file and existing MySQL account"
    )
  done
  rm -f "$ROOT_CNF"; ROOT_CNF=""
  bash deploy/dev/create-keys.sh
}
launch(){
  local name="$1" db="$2" p stamp i wait_seconds=30
  shift 2
  if [[ "$name" == admin-api || "$name" == evidence-storage-monitor ]]; then wait_seconds=180; fi
  say "Starting $name"
  (
    if [[ -n "$db" ]]; then
      set -a; . "$ROOT/secrets/$db.db.env"; set +a
      export DB_HOST=127.0.0.1 DB_PORT="$DEV_DB_PORT"
    fi
    if [[ "$name" == web ]]; then cd "$ROOT/web"; fi
    exec nohup "$@"
  ) >> "$LOG/$name.log" 2>&1 < /dev/null &
  p=$!
  stamp="$(ps -p "$p" -o lstart= 2>/dev/null)" || die "$name exited; see $LOG/$name.log"
  printf '%s\n%s\n' "$p" "$stamp" > "$STATE/$name.pid"
  for ((i=0;i<wait_seconds;i++)); do
    kill -0 "$p" 2>/dev/null || die "$name exited; see $LOG/$name.log"
    if pid_of "$name" >/dev/null && owns_ports "$name" "$p"; then
      # The evidence monitor may report unhealthy until its initial full check.
      # Its status will still show UNREADY; never bypass malware/storage checks.
      if [[ "$name" == evidence-storage-monitor ]] || http_ready "$name"; then
        if [[ -z "$(ports_for "$name")" ]]; then sleep 1; pid_of "$name" >/dev/null || die "$name exited"; fi
        return 0
      fi
    fi
    sleep 1
  done
  die "$name readiness timeout; see $LOG/$name.log"
}
start_all(){
  local name p running=0
  lock
  for name in "${SERVICES[@]}"; do
    if pid_of "$name" >/dev/null; then running=$((running+1)); fi
  done
  if [[ "$running" == "${#SERVICES[@]}" ]]; then status_all; return; fi
  [[ "$running" == 0 ]] || die "Partial stack running; run ./dev.sh stop before start"
  for name in go node npm mysql openssl curl nc lsof ps shasum; do need "$name"; done
  go version | grep -Eq 'go1\.26(\.|[[:space:]])' || die "Select Go 1.26.x in ServBay"
  [[ "$(node -p 'process.versions.node.split(".")[0]')" == 24 ]] || die "Select Node.js 24 in ServBay"
  MYSQL_BIN="$(command -v mysql)"
  for p in "${PORTS[@]}"; do
    if lsof -nP -iTCP:"$p" -sTCP:LISTEN -t >/dev/null 2>&1 || nc -z -w 1 127.0.0.1 "$p" >/dev/null 2>&1; then
      die "Port $p is already occupied; no foreign process will be stopped"
    fi
  done
  load_config
  DEV_DB_PORT="$DB_PORT"
  prepare_db
  mkdir -p "$BIN"
  say "Building Go services..."
  for name in "${SERVICES[@]}"; do
    [[ "$name" == web ]] && continue
    go build -o "$BIN/$name" "./cmd/$name"
  done
  say "Installing locked Web dependencies..."
  (cd web && npm ci)
  ROLLBACK=1
  launch system-rpc system "$BIN/system-rpc"
  launch merchant-rpc merchant "$BIN/merchant-rpc"
  launch channel-rpc channel "$BIN/channel-rpc"
  launch ledger-rpc ledger "$BIN/ledger-rpc"
  launch trade-rpc trade "$BIN/trade-rpc"
  launch admin-api "" "$BIN/admin-api"
  launch payment-api "" "$BIN/payment-api"
  launch worker "" "$BIN/worker"
  launch ledger-settlement-worker ledger "$BIN/ledger-settlement-worker"
  launch ledger-sla-worker ledger "$BIN/ledger-sla-worker"
  launch ledger-eod ledger "$BIN/ledger-eod"
  launch evidence-storage-monitor "" "$BIN/evidence-storage-monitor"
  launch web "" "$(command -v node)" "$ROOT/web/node_modules/vite/bin/vite.js" --host 127.0.0.1 --port 5173 --strictPort
  ROLLBACK=0
  say "Admin:    http://127.0.0.1:5173/admin/"
  say "Merchant: http://127.0.0.1:5173/merchant/"
  say "Cashier:  http://127.0.0.1:5173/cashier/"
  say "Go changes require stop/start; Vite supports frontend HMR."
  status_all || say "Some health checks are not ready. Inspect logs; no production switch was changed."
}
[[ "$#" == 1 ]] || { say "Usage: $0 start|stop|status"; exit 2; }
case "$1" in
  start) start_all;;
  stop) lock; stop_all; say "GoPay stopped. ServBay dependencies left running.";;
  status) status_all;;
  *) say "Usage: $0 start|stop|status"; exit 2;;
esac
