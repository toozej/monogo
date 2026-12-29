#!/usr/bin/env bash
set -euo pipefail

echo "Read podcast subscriptions from OPML."
go test -count=1 -v -run '^TestDemo$' "${APP_DIR:-apps/podgrab}/service"
