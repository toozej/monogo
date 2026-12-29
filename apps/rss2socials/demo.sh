#!/usr/bin/env bash
set -euo pipefail

echo "Filter duplicate posts and drafts."
go test -count=1 -v -run '^TestDemo$' "${APP_DIR:-apps/rss2socials}/internal/rss2socials"
