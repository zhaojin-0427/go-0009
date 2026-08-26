#!/usr/bin/env bash
set -euo pipefail

smoke_dir="$(mktemp -d "$PWD/.benzhi-smoke.XXXXXX")"
server_pid=""
port="${BENZHI_SMOKE_PORT:-18080}"

cleanup() {
  if [[ -n "$server_pid" ]] && kill -0 "$server_pid" 2>/dev/null; then
    kill "$server_pid" 2>/dev/null || true
    wait "$server_pid" 2>/dev/null || true
  fi
  find "$smoke_dir" -type f -delete 2>/dev/null || true
  find "$smoke_dir" -depth -type d -empty -delete 2>/dev/null || true
}
trap cleanup EXIT INT TERM

GOPROXY=off GOCACHE="$smoke_dir/gocache" go build -buildvcs=false -o "$smoke_dir/server" ./cmd/server
HTTP_ADDRESS="127.0.0.1:$port" DATABASE_PATH="$smoke_dir/smoke.db" \
  "$smoke_dir/server" >"$smoke_dir/server.log" 2>&1 &
server_pid=$!

ready=""
for _ in $(seq 1 80); do
  if ready="$(curl --silent --show-error --fail "http://127.0.0.1:$port/health/ready" 2>/dev/null)"; then
    break
  fi
  if ! kill -0 "$server_pid" 2>/dev/null; then
    sed -n '1,120p' "$smoke_dir/server.log" >&2
    exit 1
  fi
  sleep 0.1
done
[[ "$ready" == *'"status":"ready"'* ]]

created="$(curl --silent --show-error --fail \
  -H 'Content-Type: application/json' \
  -H 'Idempotency-Key: benzhi-smoke-admission' \
  --data '{"drug_code":"SMOKE-RX","lot_number":"SMOKE-LOT","expiry_date":"2099-01-01T00:00:00Z","quantity":2,"unit_capacity":3,"location_id":"cold-A","zone_id":"cold-2-8"}' \
  "http://127.0.0.1:$port/v1/batches")"
[[ "$created" == *'"status":"STORED"'* ]]
[[ "$created" == *'"occupied_units":6'* ]]

audit="$(curl --silent --show-error --fail "http://127.0.0.1:$port/v1/audit?after_seq=0")"
[[ "$audit" == *'"event_type":"batch.admitted"'* ]]

echo "benzhi smoke passed"
