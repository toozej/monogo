#!/usr/bin/env bash
set -euo pipefail

echo "Render a sample profile."
go test -count=1 -v -run '^TestDemo$' "${APP_DIR:-apps/github-readme-gen}/internal/readme"
