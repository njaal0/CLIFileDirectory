#!/bin/bash
# Checks formatting, runs go vet and runs all Go tests.
set -euo pipefail
cd "$(dirname "$0")/.."

unformatted=$(gofmt -l .)
if [ -n "$unformatted" ]; then
    gofmt -d .
    exit 1
fi

go vet ./...

log=$(mktemp)
trap 'rm -f "$log"' EXIT
if ! go test -race ./... 2>&1 | tee "$log"; then
    if [ "${GITHUB_ACTIONS:-}" = true ]; then
        # Show the failures on the summary page too.
        details=$(grep -vE '^(ok|\?) ' "$log" | tail -n 60)
        details=${details//'%'/%25}
        details=${details//$'\n'/%0A}
        echo "::error title=go test::$details"
    fi
    exit 1
fi
