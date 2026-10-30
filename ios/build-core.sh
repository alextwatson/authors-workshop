#!/usr/bin/env bash
# Builds the shared Go code (../core, through the ../mobile wrapper) into
# WorkshopCore.xcframework for the iPhone app. Re-run after changing core/ or
# mobile/. Needs gomobile once:
#   go install golang.org/x/mobile/cmd/gomobile@latest && gomobile init
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:$(go env GOPATH)/bin"
gomobile bind -target ios,iossimulator -iosversion 17.0 -o ios/WorkshopCore.xcframework ./mobile
