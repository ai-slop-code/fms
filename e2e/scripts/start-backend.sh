#!/usr/bin/env bash
# Starts the FMS backend for Playwright e2e runs against the embedded PWA.
# The frontend must be built and embedded first (`make build-frontend`).
#
# Playwright launches this via the `webServer` block in playwright.config.ts and
# waits for /healthz before running specs.
set -euo pipefail

cd "$(dirname "$0")/../../backend"

export FMS_ENV="${FMS_ENV:-development}"
export FMS_HTTP_ADDR="${FMS_HTTP_ADDR:-:8080}"

# Use an isolated data dir so e2e runs never touch local dev data, and start
# from a clean slate every run.
export FMS_DATA_DIR="${FMS_DATA_DIR:-$(mktemp -d -t fms-e2e-data)}"

# Supply the same valid, well-known development-only key used by the app by
# default. This keeps e2e isolated while remaining explicit. NOT a production secret.
export FMS_MASTER_KEY="${FMS_MASTER_KEY:-7DnZRLvMsFeC+ZowBDp+bsmUWTUDBGfyE3o7E/I3hu8=}"

exec go run ./cmd/fms
