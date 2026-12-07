#!/bin/sh
# run.sh builds the app (mygo build -debug, which keeps the automation
# plugin) into a directory of its own and runs the soak test against it:
# a separate instance with its own data directory and automation socket,
# 20 agents streaming, sampled every minute, then left idle. See soak.go.
#
#   app/soak/run.sh                          # 30 min at 4x (= 2 h of stream) + 5 min idle
#   SOAK_STREAM=2h SOAK_RATE=1 app/soak/run.sh
#   SOAK_SKIP_BUILD=1 SOAK_BUILD=/path app/soak/run.sh   # reuse a build
#
# Knobs: SOAK_AGENTS (20), SOAK_RATE (4 events/s per agent), SOAK_STREAM
# (30m), SOAK_IDLE (5m), SOAK_EVERY (1m), SOAK_OUT (soak-out under the
# build dir), SOAK_BUILD (a temp dir). Exit status 1 when over budget.
set -eu
app=$(cd "$(dirname "$0")/.." && pwd)
build=${SOAK_BUILD:-${TMPDIR:-/tmp}/paddock-soak-build}
out=${SOAK_OUT:-$build/soak-out}
cd "$app"
if [ -z "${SOAK_SKIP_BUILD:-}" ]; then
  go tool mygo build -debug -o "$build"
fi
bundle=$(ls -d "$build"/darwin-*/Paddock.app | head -1)
go run ./soak/cmd/soak -app "$bundle" -out "$out" \
  -agents "${SOAK_AGENTS:-20}" -rate "${SOAK_RATE:-4}" \
  -stream "${SOAK_STREAM:-30m}" -idle "${SOAK_IDLE:-5m}" -every "${SOAK_EVERY:-1m}"
