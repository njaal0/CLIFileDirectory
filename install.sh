#!/bin/sh
# Installs navcd and adds it to your shell in one step.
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
        armv6* | armv7* | armv8l) arch=armv6 ;; # 32-bit, such as older Raspberry Pis
        *) return 1 ;;
    esac
    archive=navcd_${os}_${arch}.tar.gz
}

main() {
    # When piped into sh, $0 is the shell and not this file.
    script_dir=""
    if [ -f "$0" ]; then
        script_dir=$(cd "$(dirname "$0")" && pwd)
    fi

    if [ -n "$script_dir" ] && [ -f "$script_dir/cmd/navcd/main.go" ]; then
        has go || fail "Go is required to build from source (https://go.dev/dl/)"
        echo "→ Building navcd from $script_dir"
        (cd "$script_dir" && go install ./cmd/navcd)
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
            tar -xzf "$tmp/$archive" -C "$tmp" navcd

            bin_dir=${NAVCD_BIN_DIR:-$HOME/.local/bin}
            mkdir -p "$bin_dir"
            bin_dir=$(cd "$bin_dir" && pwd)
            # Replacing the file in one step is safe even if navcd is running.
            cp "$tmp/navcd" "$bin_dir/.navcd.new"
            chmod 755 "$bin_dir/.navcd.new"
            mv -f "$bin_dir/.navcd.new" "$bin_dir/navcd"
            echo "→ Installed $bin_dir/navcd"
        elif has go; then
            echo "→ No download available, building from source with Go"
            go install "$module/cmd/navcd@latest"
            bin_dir=$(go_bin_dir)
        else
            fail "no download available for this computer, and Go isn't installed (https://go.dev/dl/)"
        fi
    fi

    # The full path works even if the folder isn't on PATH.
    "$bin_dir/navcd" --setup "$@"
}

# On the last line, so that nothing runs if the script is only partly downloaded.
main "$@"
