#!/usr/bin/env sh
set -eu

ROOT_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
BACKEND_DIR="${ROOT_DIR}/backend"

if [ ! -f "${BACKEND_DIR}/go.mod" ]; then
  echo "Could not find backend/go.mod from ${ROOT_DIR}."
  echo "Run this script from the BitBites repo root."
  exit 1
fi

cd "${BACKEND_DIR}"

if ! command -v go >/dev/null 2>&1; then
  echo "Go is required to run the BitBites backend."
  echo "If you are using WSL, install Go inside Ubuntu, not only on Windows."
  echo "Then run: ./install-backend.sh"
  exit 1
fi

export BITBITES_ADDR="${BITBITES_ADDR:-:8080}"
export BITBITES_DATA_DIR="${BITBITES_DATA_DIR:-data}"
BITBITES_PORT="${BITBITES_ADDR##*:}"
if [ -z "${BITBITES_PORT}" ] || [ "${BITBITES_PORT}" = "${BITBITES_ADDR}" ]; then
  BITBITES_PORT="8080"
fi

echo "Backend directory: $(pwd)"
echo "Starting BitBites backend on ${BITBITES_ADDR}"
echo "Local health check: http://localhost:${BITBITES_PORT}/api/health"
echo "Run ./show-network.sh in another terminal for the exact phone URL."
go run ./cmd/bitbites-server
