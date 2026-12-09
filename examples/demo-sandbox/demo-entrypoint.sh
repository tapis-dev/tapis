#!/bin/sh
set -eu

PORT="${PORT:-8080}"
RESET_INTERVAL="${DEMO_RESET_INTERVAL_SECONDS:-3600}"
DATA_DIR="/data"
DB_PATH="${DATA_DIR}/tapis.db"
PIPELINE="/app/demo-pipelines/supplier_invoices.yaml"

seed_samples() {
  # Wait up to 15s for the local HTTP server to become healthy
  i=0
  while [ "$i" -lt 30 ]; do
    if wget -qO- "http://127.0.0.1:${PORT}/api/v1/health" >/dev/null 2>&1; then
      break
    fi
    i=$((i + 1))
    sleep 0.5
  done
  # Pre-populate a clean Needs Review + Auto-Approved sample pair so visitors see value immediately
  wget -qO- --header="Content-Type: application/json" --post-data='{}' \
    "http://127.0.0.1:${PORT}/api/v1/pipelines/supplier_invoices/sample" >/dev/null 2>&1 || true
}

start_server() {
  rm -rf "${DATA_DIR:?}"/*
  # Hard-lock global zero-egress air-gapped mode so anonymous visitors cannot bypass local_only by editing YAML.
  export TAPIS_FORCE_LOCAL_ONLY=true
  /usr/local/bin/tapis up \
    --addr "0.0.0.0:${PORT}" \
    --db "${DB_PATH}" \
    --data-dir "${DATA_DIR}" \
    --pipeline "${PIPELINE}" &
  SERVER_PID=$!
  seed_samples
}

trap 'kill "${SERVER_PID:-0}" 2>/dev/null || true; exit 0' INT TERM

while true; do
  start_server
  if [ "${RESET_INTERVAL}" -le 0 ] 2>/dev/null; then
    wait "${SERVER_PID}"
    exit $?
  fi
  sleep "${RESET_INTERVAL}" &
  SLEEP_PID=$!
  wait "${SLEEP_PID}" || true
  echo "[demo-sandbox] Resetting ephemeral sandbox database after ${RESET_INTERVAL}s..." >&2
  kill "${SERVER_PID}" 2>/dev/null || true
  wait "${SERVER_PID}" 2>/dev/null || true
done
