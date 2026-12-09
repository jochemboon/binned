#!/usr/bin/env bash
set -euo pipefail

if [[ ! -x dist/binserve || ! -x dist/binned ]] || { [[ ! -f dist/apps/home.elf ]] && ! find dist/apps -maxdepth 3 -name 'home.elf' -print -quit 2>/dev/null | grep -q .; }; then
  echo "[run.sh] Building binaries..."
  make all
fi

ADDR_DIR="$(mktemp -d "${XDG_RUNTIME_DIR:-/tmp}/binbrowse-run.XXXXXX")"
chmod 0700 "${ADDR_DIR}"
ADDR_FILE="${ADDR_DIR}/addr"

LISTEN_ADDR="${BINBROWSE_HOST:-127.0.0.1}:${BINBROWSE_PORT:-8080}"
./dist/binserve -addr "${LISTEN_ADDR}" -addr-file "${ADDR_FILE}" -apps dist/apps &
SRV_PID=$!
trap 'kill "${SRV_PID}" 2>/dev/null || true; rm -rf "${ADDR_DIR}"' EXIT

for _ in $(seq 1 50); do
  if [[ -s "${ADDR_FILE}" ]]; then
    break
  fi
  sleep 0.05
done

if [[ ! -s "${ADDR_FILE}" ]]; then
  echo "[run.sh] binserve failed to start" >&2
  exit 1
fi

BASE_URL="$(tr -d '\r\n' < "${ADDR_FILE}")"
./dist/binned --url "${BASE_URL}/" "$@"
