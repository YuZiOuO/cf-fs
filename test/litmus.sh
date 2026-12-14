#!/usr/bin/env bash
set -euo pipefail

if ! command -v litmus >/dev/null 2>&1; then
  printf '%s\n' "litmus is required; install Apache Litmus before running this test." >&2
  exit 127
fi

litmus_username="test"
litmus_password="test"
litmus_root_token="litmus-root"

base_url="http://127.0.0.1:8787"
runtime_dir="$(mktemp -d "${TMPDIR:-/tmp}/litmus.XXXXXX")"

server_pid=""

cleanup() {
  if [[ -n "$server_pid" ]]; then
    kill "$server_pid" 2>/dev/null || true
    wait "$server_pid" 2>/dev/null || true
  fi
  rm -rf "$runtime_dir"
}

start_server() {
  XDG_CONFIG_HOME="$runtime_dir/config" bunx wrangler dev \
    --persist-to "$runtime_dir/state" \
    --log-level warn \
    --var "USERNAME:$litmus_username" \
    --var "PASSWORD:$litmus_password" \
    --var "ROOT_TOKEN:$litmus_root_token" &
  server_pid=$!
}

wait_for_server() {
  printf 'Waiting for server at %s' "$base_url"
  for _ in {1..60}; do
    if curl --silent --output /dev/null "$base_url/"; then
      printf ' ready (%s)\n' "$base_url"
      return 0
    fi
    printf '.'
    sleep 0.5
  done
  printf ' timed out\n'
  return 1
}

trap cleanup EXIT
start_server
wait_for_server
curl --fail-with-body --silent --show-error \
  -X POST "$base_url/__cf_fs/shell/mount" \
  -H "Authorization: Bearer $litmus_root_token" \
  -H "Content-Type: application/json" \
  -d '{"json":{"path":"/","config":{"type":"r2","binding":"BUCKET"}}}'
litmus -k "$base_url/" "$litmus_username" "$litmus_password" 2>&1 |
  tee "$runtime_dir/litmus.log"
if grep -Eq 'FAIL \(|OOPS unexpected test result' "$runtime_dir/litmus.log"; then
  exit 1
fi
