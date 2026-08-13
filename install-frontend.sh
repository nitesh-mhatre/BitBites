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
  echo "npm is required to install the BitBites frontend dependencies."
  echo "If you are using WSL, install Node.js/npm inside Ubuntu, not only on Windows."
  exit 1
fi

echo "Frontend directory: $(pwd)"
echo "Installing frontend dependencies..."
npm install
npm ls babel-preset-expo >/dev/null

echo "Project Expo version: $(npm run --silent expo:version)"
echo "Frontend install complete."
