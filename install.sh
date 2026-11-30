#!/bin/sh
# Installs filenav and the `navcd` shell command in one step.
#
#   From a clone (needs Go):   ./install.sh
#   Without one:               curl -fsSL https://raw.githubusercontent.com/njaal0/CLIFileDirectory/main/install.sh | sh
#
# Without a clone, this downloads a finished program and checks it against the
# release's checksums. If there isn't one, it builds from source using Go.
#
# Pass a shell name (zsh, bash, fish) to override auto-detection:
#   ./install.sh bash        or:  curl … | sh -s -- bash
#
# Downloads are installed in ~/.local/bin. Set NAVCD_BIN_DIR to change that.
set -eu

module=github.com/njaal0/CLIFileDirectory
downloads=${NAVCD_DOWNLOAD_URL:-https://$module/releases/latest/download}
tmp=""

fail() {
    echo "error: $*" >&2
    exit 1
}

has() { command -v "$1" >/dev/null 2>&1; }

go_bin_dir() {
    dir=$(go env GOBIN)
    [ -n "$dir" ] || dir="$(go env GOPATH)/bin"
    echo "$dir"
}

sha256() {
    if has sha256sum; then
        sha256sum "$1" | cut -d ' ' -f 1
    elif has shasum; then
        shasum -a 256 "$1" | cut -d ' ' -f 1
    else
        fail "can't check the download: neither sha256sum nor shasum was found"
    fi
}

# Sets $archive to the name of the download for this computer. Fails if there
# isn't one.
find_archive() {
    case $(uname -s) in
        Darwin) os=darwin ;;
        Linux) os=linux ;;
        *) return 1 ;;
    esac
    case $(uname -m) in
        x86_64 | amd64) arch=amd64 ;;
        arm64 | aarch64) arch=arm64 ;;
        *) return 1 ;;
    esac
    archive=filenav_${os}_${arch}.tar.gz
}

main() {
    # When piped into sh, $0 is the shell and not this file.
    script_dir=""
    if [ -f "$0" ]; then
        script_dir=$(cd "$(dirname "$0")" && pwd)
    fi

    if [ -n "$script_dir" ] && [ -f "$script_dir/cmd/filenav/main.go" ]; then
        has go || fail "Go is required to build from source (https://go.dev/dl/)"
        echo "→ Building filenav from $script_dir"
        (cd "$script_dir" && go install ./cmd/filenav)
        bin_dir=$(go_bin_dir)
    else
        tmp=$(mktemp -d)
        trap 'rm -rf "$tmp"' EXIT
        trap 'exit 1' HUP INT TERM

        if find_archive && curl -fsSL "$downloads/$archive" -o "$tmp/$archive"; then
            echo "→ Downloaded $archive"
            # From here on, problems are never worked around: a download that
            # can't be checked must not be installed.
            curl -fsSL "$downloads/checksums.txt" -o "$tmp/checksums.txt" ||
                fail "couldn't download the checksums, so nothing was installed"
            expected=$(awk -v name="$archive" '$2 == name { print $1 }' "$tmp/checksums.txt")
            actual=$(sha256 "$tmp/$archive")
            if [ -z "$expected" ] || [ "$expected" != "$actual" ]; then
                fail "the download doesn't match its checksum, so nothing was installed"
            fi
            tar -xzf "$tmp/$archive" -C "$tmp" filenav

            bin_dir=${NAVCD_BIN_DIR:-$HOME/.local/bin}
            mkdir -p "$bin_dir"
            bin_dir=$(cd "$bin_dir" && pwd)
            # Replacing the file in one step is safe even if filenav is running.
            cp "$tmp/filenav" "$bin_dir/.filenav.new"
            chmod 755 "$bin_dir/.filenav.new"
            mv -f "$bin_dir/.filenav.new" "$bin_dir/filenav"
            echo "→ Installed $bin_dir/filenav"
        elif has go; then
            echo "→ No download available, building from source with Go"
            go install "$module/cmd/filenav@latest"
            bin_dir=$(go_bin_dir)
        else
            fail "no download available for this computer, and Go isn't installed (https://go.dev/dl/)"
        fi
    fi

    # The full path works even if the folder isn't on PATH.
    "$bin_dir/filenav" install "$@"
}

# On the last line, so that nothing runs if the script is only partly downloaded.
main "$@"
