#!/usr/bin/env bash
# Smoke test: build the image, start it with compose, check it serves the API
# and the SPA, and that it created warden.yaml in the data directory.
set -euo pipefail

cd "$(dirname "$0")/.."
COMPOSE="docker compose -f deploy/compose.yaml"

WARDEN_DATA_DIR="$(mktemp -d)"
export WARDEN_DATA_DIR
export WARDEN_HTTP_PORT="${WARDEN_HTTP_PORT:-18080}"
export WARDEN_UID="$(id -u)" WARDEN_GID="$(id -g)"
export DOCKER_GID="$(stat -c %g /var/run/docker.sock)"
export COMPOSE_PROJECT_NAME="warden-smoke"

cleanup() {
  $COMPOSE down --volumes --remove-orphans >/dev/null 2>&1 || true
  rm -rf "$WARDEN_DATA_DIR"
}
trap cleanup EXIT

$COMPOSE --profile proxy config -q
$COMPOSE up -d --build

for _ in $(seq 1 60); do
  if curl -fsS "http://127.0.0.1:${WARDEN_HTTP_PORT}/api/health" >/dev/null 2>&1; then break; fi
  sleep 1
done
curl -fsS "http://127.0.0.1:${WARDEN_HTTP_PORT}/api/health" | grep -q '"status":"ok"'
curl -fsS "http://127.0.0.1:${WARDEN_HTTP_PORT}/servers/x" | grep -q 'id="app"'
# The web port must be published on localhost only by default.
$COMPOSE port warden 8080 | grep -q '^127\.0\.0\.1:'
test -f "$WARDEN_DATA_DIR/warden.yaml"
test -f "$WARDEN_DATA_DIR/warden.db"

echo "SMOKE OK"
