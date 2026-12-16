#!/usr/bin/env bash
# Smoke test: build the image, then install it like a user would (compose.yaml
# alone in an empty folder), check it serves the API and the SPA, created
# warden.yaml in ./data and found that folder on the host.
set -euo pipefail

cd "$(dirname "$0")/.."
INSTALL_DIR="$(mktemp -d)"
cp deploy/compose.yaml "$INSTALL_DIR/"
mkdir "$INSTALL_DIR/data"
# The runner's user may not be 1000: run Warden as that user, as the doc says.
cat > "$INSTALL_DIR/compose.override.yaml" <<EOF
services:
  warden:
    environment: { WARDEN_DATA_UID: $(id -u), WARDEN_DATA_GID: $(id -g) }
EOF
COMPOSE="docker compose -f $INSTALL_DIR/compose.yaml -f $INSTALL_DIR/compose.override.yaml"
export WARDEN_HTTP_PORT="${WARDEN_HTTP_PORT:-18080}"
export COMPOSE_PROJECT_NAME="warden-smoke"
export WARDEN_IMAGE="warden:smoke"

cleanup() {
  $COMPOSE down --volumes --remove-orphans >/dev/null 2>&1 || true
  docker image rm "$WARDEN_IMAGE" >/dev/null 2>&1 || true
  rm -rf "$INSTALL_DIR"
}
trap cleanup EXIT

$COMPOSE --profile proxy config -q
# The bundled Caddy must get its config inline (the compose file is downloaded alone).
# Captured first: grep -q quitting early must not SIGPIPE the producer under pipefail.
config=$($COMPOSE --profile proxy config)
grep -q "reverse_proxy warden:8080" <<<"$config"
docker build -q -f deploy/Dockerfile -t "$WARDEN_IMAGE" . >/dev/null
$COMPOSE up -d

for _ in $(seq 1 60); do
  if curl -fsS "http://127.0.0.1:${WARDEN_HTTP_PORT}/api/health" >/dev/null 2>&1; then break; fi
  sleep 1
done
curl -fsS "http://127.0.0.1:${WARDEN_HTTP_PORT}/api/health" | grep -q '"status":"ok"'
curl -fsS "http://127.0.0.1:${WARDEN_HTTP_PORT}/servers/x" | grep -q 'id="app"'
# The web port must be published on localhost only by default.
$COMPOSE port warden 8080 | grep -q '^127\.0\.0\.1:'
test -f "$INSTALL_DIR/data/warden.yaml"
test -f "$INSTALL_DIR/data/warden.db"
# Warden dropped root: its files belong to the user it was told to run as.
test "$(stat -c %u "$INSTALL_DIR/data/warden.db")" = "$(id -u)"
# Warden reached the Docker socket without DOCKER_GID and found ./data on the host.
logs=$($COMPOSE logs warden)
if grep -q 'server management disabled' <<<"$logs"; then
  tail -5 <<<"$logs"
  exit 1
fi

echo "SMOKE OK"
