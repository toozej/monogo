#!/usr/bin/env bash
set -euo pipefail

echo "Extract artists from a concert lineup."
go test -count=1 -v -run '^TestDemo$' "${APP_DIR:-apps/go-listen}/internal/services/scraper"
