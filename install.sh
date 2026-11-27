#!/bin/sh
# Installs filenav and the `navcd` shell command in one step.
#
#   From a clone:   ./install.sh
#   Without one:    curl -fsSL https://raw.githubusercontent.com/njaal0/CLIFileDirectory/main/install.sh | sh
#
# Pass a shell name (zsh, bash, fish) to override auto-detection:  ./install.sh bash
set -eu

if ! command -v go >/dev/null 2>&1; then
    echo "error: Go is required (https://go.dev/dl/)" >&2
    exit 1
fi

script_dir=$(cd "$(dirname "$0")" 2>/dev/null && pwd || echo "")
if [ -n "$script_dir" ] && [ -f "$script_dir/cmd/filenav/main.go" ]; then
    echo "→ Building filenav from $script_dir"
    (cd "$script_dir" && go install ./cmd/filenav)
else
    echo "→ Installing filenav from GitHub"
    go install github.com/njaal0/CLIFileDirectory/cmd/filenav@latest
fi

bin_dir=$(go env GOBIN)
[ -n "$bin_dir" ] || bin_dir="$(go env GOPATH)/bin"

# Calls the binary by its full path, so this works even when Go's bin
# directory isn't on PATH.
"$bin_dir/filenav" install "$@"
