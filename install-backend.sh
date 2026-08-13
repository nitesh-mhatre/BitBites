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
  echo "Go is required to install the BitBites backend dependencies."
  echo "If you are using WSL, install Go inside Ubuntu, not only on Windows."
  exit 1
fi

echo "Backend directory: $(pwd)"
echo "Downloading backend Go modules..."
go mod download

echo "Backend install complete."
