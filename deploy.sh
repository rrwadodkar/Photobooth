#!/usr/bin/env bash
# =============================================================================
# Photobooth Cross-Environment Docker Deployment Script (Linux / macOS / Pi)
#
# Usage:
#   ./deploy.sh                        # uses .env (auto-created from .env.example)
#   ./deploy.sh prod.properties        # uses custom environment properties file
#   ./deploy.sh prod.properties --no-build
#   ./deploy.sh prod.properties --down
#   ./deploy.sh prod.properties --status
# =============================================================================
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$ROOT_DIR"

ENV_FILE=".env"
ACTION="up"
BUILD_FLAG="--build"

for arg in "$@"; do
  case "$arg" in
    --no-build) BUILD_FLAG="" ;;
    --down) ACTION="down" ;;
    --status) ACTION="status" ;;
    --logs) ACTION="logs" ;;
    --help|-h)
      sed -n '2,12p' "$0"
      exit 0
      ;;
    *)
      if [[ "$arg" != -* ]]; then
        ENV_FILE="$arg"
      else
        echo "Unknown option: $arg" >&2
        exit 1
      fi
      ;;
  esac
done

if ! command -v docker >/dev/null 2>&1; then
  echo "Error: docker is not installed or not in PATH." >&2
  exit 1
fi

if ! docker compose version >/dev/null 2>&1; then
  echo "Error: 'docker compose' plugin is required." >&2
  exit 1
fi

gen_secret() {
  if command -v openssl >/dev/null 2>&1; then
    openssl rand -hex 32
  elif command -v python3 >/dev/null 2>&1; then
    python3 -c "import secrets; print(secrets.token_hex(32))"
  else
    tr -dc 'a-f0-9' </dev/urandom | head -c 64
  fi
}

if [[ ! -f "$ENV_FILE" ]]; then
  if [[ -f ".env.example" ]]; then
    cp ".env.example" "$ENV_FILE"
    echo "[deploy] Created $ENV_FILE from .env.example"
  else
    echo "Error: $ENV_FILE not found and .env.example missing." >&2
    exit 1
  fi
fi

# Replace any CHANGE_ME_* placeholders automatically with fresh cryptographic secrets
replace_placeholder() {
  local key="$1"
  local required="${2:-false}"
  local current
  current="$(grep -E "^${key}=" "$ENV_FILE" | head -n1 | cut -d'=' -f2- || true)"
  if ! grep -qE "^${key}=" "$ENV_FILE" && [[ "$required" != "true" ]]; then
    return 0
  fi
  if [[ -z "$current" || "$current" == CHANGE_ME_* || "$current" == "your_secure_password_here" || "$current" == "change_this_to_a_random_secret" ]]; then
    local val
    val="$(gen_secret)"
    if grep -qE "^${key}=" "$ENV_FILE"; then
      sed -i.bak "s|^${key}=.*|${key}=${val}|" "$ENV_FILE"
      rm -f "${ENV_FILE}.bak"
    else
      printf '%s=%s\n' "$key" "$val" >> "$ENV_FILE"
    fi
    echo "[deploy] Generated strong random secret for ${key} in $ENV_FILE"
  fi
}

replace_placeholder "DB_PASSWORD" "true"
replace_placeholder "JWT_SECRET" "true"
replace_placeholder "SETTINGS_ENCRYPTION_KEY" "false"
replace_placeholder "VAULT_TOKEN" "false"
replace_placeholder "INGEST_PASSWORD" "false"

chmod 600 "$ENV_FILE" || true

COMPOSE=(docker compose --env-file "$ENV_FILE")

case "$ACTION" in
  down)
    "${COMPOSE[@]}" down
    exit 0
    ;;
  status)
    "${COMPOSE[@]}" ps
    exit 0
    ;;
  logs)
    "${COMPOSE[@]}" logs -f --tail=100
    exit 0
    ;;
esac

# Ensure configured library folder exists so bind mount never fails silently
LIB_DIR="$(grep -E '^LIBRARY_HOST_DIR=' "$ENV_FILE" | head -n1 | cut -d'=' -f2- || true)"
LIB_DIR="${LIB_DIR:-./library}"
if [[ ! -d "$LIB_DIR" ]]; then
  mkdir -p "$LIB_DIR"
  echo "[deploy] Created library folder: $LIB_DIR"
fi
STORAGE_DIR="$(grep -E '^STORAGE_HOST_DIR=' "$ENV_FILE" | head -n1 | cut -d'=' -f2- || true)"
STORAGE_DIR="${STORAGE_DIR:-./data/storage}"
if [[ ! -d "$STORAGE_DIR" ]]; then
  mkdir -p "$STORAGE_DIR"
  echo "[deploy] Created storage folder: $STORAGE_DIR"
fi

echo "[deploy] Starting infrastructure services (db, redis, vault)..."
"${COMPOSE[@]}" up -d db redis vault

echo "[deploy] Applying database migrations..."
"${COMPOSE[@]}" up migrate

echo "[deploy] Starting application services (api, ai-worker, frontend)..."
if [[ -n "$BUILD_FLAG" ]]; then
  "${COMPOSE[@]}" up -d --build api ai-worker frontend
else
  "${COMPOSE[@]}" up -d api ai-worker frontend
fi

API_PORT="$(grep -E '^API_PORT=' "$ENV_FILE" | head -n1 | cut -d'=' -f2- || true)"
API_PORT="${API_PORT:-8080}"
FRONTEND_PORT="$(grep -E '^FRONTEND_PORT=' "$ENV_FILE" | head -n1 | cut -d'=' -f2- || true)"
FRONTEND_PORT="${FRONTEND_PORT:-3000}"

echo "[deploy] Waiting for API readiness on http://127.0.0.1:${API_PORT}/readyz ..."
for _ in $(seq 1 30); do
  if curl -fsS "http://127.0.0.1:${API_PORT}/readyz" >/dev/null 2>&1; then
    echo "[deploy] Photobooth is ready at http://localhost:${FRONTEND_PORT}"
    "${COMPOSE[@]}" ps
    exit 0
  fi
  sleep 2
done

echo "[deploy] Warning: API did not become ready within 60s. Recent logs:" >&2
"${COMPOSE[@]}" logs --tail=30 api >&2 || true
exit 1
