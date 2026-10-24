#!/usr/bin/env bash
# Check the project for errors, then launch the app in dev mode.
set -euo pipefail
cd "$(dirname "$0")"

# Wails v2 can't read packages built by Go 1.27+, so use a 1.25 toolchain
# (go downloads it once). See AGENTS.md.
export GOTOOLCHAIN=go1.25.14

WAILS="$(command -v wails || echo "$(go env GOPATH)/bin/wails")"

echo "── Go: vet ──"
go vet ./...

echo "── Go: build ──"
go build ./...

echo "── Frontend: type-check ──"
(cd frontend && npx tsc --noEmit)

echo "── All checks passed ──"
exec "$WAILS" dev
