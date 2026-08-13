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
if [ -n "${EXPO_HOST:-}" ]; then
  HOST_MODE="${EXPO_HOST}"
elif [ -r /proc/version ] && grep -qi microsoft /proc/version; then
  HOST_MODE="tunnel"
else
  HOST_MODE="lan"
fi
export EXPO_CLEAR_CACHE="${EXPO_CLEAR_CACHE:-1}"

echo "Frontend directory: $(pwd)"
echo "API URL: ${EXPO_PUBLIC_API_URL}"
echo "Expo host mode: ${HOST_MODE}"
echo "Clear Metro cache: ${EXPO_CLEAR_CACHE}"

if [ "${EXPO_PUBLIC_API_URL}" = "http://localhost:8080" ] && [ "${HOST_MODE}" != "localhost" ]; then
  echo "Note: Expo Go on your phone cannot call localhost on your computer."
  echo "Run ./show-network.sh from the repo root and use its recommended frontend command."
fi

if [ ! -d node_modules ] || [ ! -x node_modules/.bin/expo ]; then
  echo "Installing frontend dependencies..."
  npm install
fi

echo "Project Expo version: $(npm run --silent expo:version)"
echo "Starting BitBites frontend with API ${EXPO_PUBLIC_API_URL}"
if [ "${EXPO_CLEAR_CACHE}" = "1" ]; then
  npm run start -- --host "${HOST_MODE}" --clear
else
  npm run start -- --host "${HOST_MODE}"
fi
