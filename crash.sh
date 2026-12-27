#!/bin/sh
# Kills an exchange three times in the middle of heavy trading. Then every
# confirmed order is checked one by one. Works on its own copy, not on yours.
set -eu
cd "$(dirname "$0")"
dc() { docker compose -p birzha-check "$@"; }
trap 'dc --profile check down -v >/dev/null 2>&1' EXIT
dc up -d --wait exchange >/dev/null 2>&1
dc run --rm storm -n "${1:-40}" -seconds 20 &
storm=$!
for pause in 5 5 4; do
  sleep "$pause"
  dc kill -s KILL exchange >/dev/null 2>&1
  dc up -d exchange >/dev/null 2>&1
  echo "killed and started again"
done
wait "$storm"
dc logs exchange --tail 200 | grep "state is ready" | tail -3
