#!/usr/bin/env bash
set -euo pipefail

echo "Filter sample stores by stock and distance."
go test -count=1 -v -run '^TestDemo$' "${APP_DIR:-apps/go-find-liquor}/internal/search"
