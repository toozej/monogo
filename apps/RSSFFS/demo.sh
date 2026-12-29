#!/usr/bin/env bash
set -euo pipefail

echo "Discover a feed on a sample news site."
go test -count=1 -v -run '^TestDemo$' "${APP_DIR:-apps/RSSFFS}/internal/RSSFFS"
