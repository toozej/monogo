#!/usr/bin/env bash
set -euo pipefail

bin="${BIN:-out/sports2messenger}"
app_dir="${APP_DIR:-apps/sports2messenger}"
exec "${bin}" --config "${app_dir}/sports2messenger.example.yaml" --once --dry-run \
  --users '[{id: demo, endpoints: [alex-whatsapp, alex-gotify, alex-telegram], digest_time: "00:00", digest_leagues: [soccer/eng.1, football/college-football, football/college-football-fcs]}]'
