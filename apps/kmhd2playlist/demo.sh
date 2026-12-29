#!/usr/bin/env bash
set -euo pipefail

echo "Parse a sample radio playlist."
go test -count=1 -v -run '^TestDemo$' "${APP_DIR:-apps/kmhd2playlist}/internal/api"
