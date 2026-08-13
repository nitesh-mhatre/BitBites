#!/usr/bin/env sh
set -eu

ROOT_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
FRONTEND_DIR="${ROOT_DIR}/frontend"

if [ ! -f "${FRONTEND_DIR}/package.json" ]; then
  echo "Could not find frontend/package.json from ${ROOT_DIR}."
  echo "Run this script from the BitBites repo root."
  exit 1
fi

cd "${FRONTEND_DIR}"

if ! command -v npm >/dev/null 2>&1; then
  echo "npm is required to run the BitBites frontend."
  echo "If you are using WSL, install Node.js/npm inside Ubuntu, not only on Windows."
  echo "Then run: ./install-frontend.sh"
  exit 1
fi

export EXPO_PUBLIC_API_URL="${EXPO_PUBLIC_API_URL:-http://localhost:8080}"

echo "Frontend directory: $(pwd)"
echo "API URL: ${EXPO_PUBLIC_API_URL}"

if [ ! -d node_modules ] || [ ! -x node_modules/.bin/expo ]; then
  echo "Installing frontend dependencies..."
  npm install
fi

echo "Starting BitBites frontend with API ${EXPO_PUBLIC_API_URL}"
npm run start
