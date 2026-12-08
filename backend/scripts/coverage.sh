#!/usr/bin/env bash
# Runs the backend tests with coverage and fails below the threshold (default 95%).
# Needs TEST_DATABASE_URL (the migrated test database). Generated mocks, the model
# structs (no logic) and the two entry points (cmd/import and cmd/api/main.go, which only
# wire config, database and routes) are left out of the number.
set -euo pipefail

threshold="${COVERAGE_THRESHOLD:-95}"
cd "$(dirname "$0")/.."
profile="$(mktemp)"

# -p 1: the packages share one test database, so they must not run in parallel.
go test -count=1 -p 1 -coverpkg=./... -coverprofile="$profile" ./...
grep -v -E '/mocks/|/cmd/import/|/cmd/api/main\.go|/internal/model/' "$profile" > "$profile.filtered"

total="$(go tool cover -func="$profile.filtered" | awk '/^total:/ {gsub("%","",$3); print $3}')"
echo "backend coverage: ${total}% (threshold ${threshold}%)"
awk -v t="$total" -v min="$threshold" 'BEGIN { exit (t + 0 >= min + 0) ? 0 : 1 }' \
  || { echo "coverage below ${threshold}%" >&2; exit 1; }
