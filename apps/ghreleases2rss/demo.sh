#!/usr/bin/env bash
set -euo pipefail

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
bin=${BIN:-"$PWD/out/ghreleases2rss"}
cd "$work"
printf '%s\n' toozej/monogo https://github.com/golang/go > repos.txt
echo "Preview the GitHub release feeds for these repositories:"
cat repos.txt
MINIFLUX_URL=http://127.0.0.1:1 MINIFLUX_API_KEY=demo "$bin" --debug --file repos.txt
