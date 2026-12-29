#!/usr/bin/env bash
set -euo pipefail

echo "Send a page to a simulated TV."
go test -count=1 -v -run '^TestDemo$' "${APP_DIR:-apps/go-castctl}/internal/server"
