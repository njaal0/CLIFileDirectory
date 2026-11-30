#!/bin/sh
# Prints the Homebrew formula for a release:  packaging/formula.sh v1.0.0 <commit>
#
# The formula builds from source. Homebrew installs Go for that by itself, and
# unlike an unsigned download, it doesn't need to bypass macOS's security check.
set -eu

tag=${1:?usage: formula.sh <tag> <commit>}
commit=${2:?usage: formula.sh <tag> <commit>}

fail() {
    echo "error: $*" >&2
    exit 1
}

# These end up inside Ruby code, so only accept what they should look like.
# grep checks one line at a time, so first rule out other characters,
# including line breaks.
case $tag in *[!v0-9.]*) fail "the tag must look like v1.2.3" ;; esac
case $commit in *[!0-9a-f]*) fail "not a full commit ID" ;; esac
printf '%s\n' "$tag" | grep -Eqx 'v[0-9]+\.[0-9]+\.[0-9]+' || fail "the tag must look like v1.2.3"
printf '%s\n' "$commit" | grep -Eqx '[0-9a-f]{40}' || fail "not a full commit ID"

cat <<RUBY
class Navcd < Formula
  desc "Terminal file browser that takes your shell to the folder you end on"
  homepage "https://github.com/njaal0/CLIFileDirectory"
  url "https://github.com/njaal0/CLIFileDirectory.git",
      tag:      "$tag",
      revision: "$commit"
  head "https://github.com/njaal0/CLIFileDirectory.git", branch: "main"

  depends_on "go" => :build

  def install
    ldflags = "-s -w -X main.version=#{version}"
    system "go", "build", *std_go_args(output: bin/"filenav", ldflags: ldflags), "./cmd/filenav"
  end

  def caveats
    <<~EOS
      To add the navcd command to your shell, run this once:
        filenav install
      Then open a new terminal and run: navcd

      Before uninstalling, remove it from your shell with:
        filenav uninstall
    EOS
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/filenav --version")
  end
end
RUBY
