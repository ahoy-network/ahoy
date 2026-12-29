#!/bin/sh
# Prints the Homebrew formula of a published version of ahoy:
#   homebrew-formula.sh 1.2.3 checksums.txt
set -eu
version=$1 sums=$2

sum() {
	found=$(awk -v name="ahoy_$1.tar.gz" '$2 == name { print $1 }' "$sums")
	[ "${#found}" = 64 ] || { echo "$sums has no checksum of ahoy_$1.tar.gz" >&2; exit 1; }
	echo "$found"
}
# One on each line: sh only sees the last one fail.
darwin_arm64=$(sum darwin_arm64)
darwin_amd64=$(sum darwin_amd64)
linux_arm64=$(sum linux_arm64)
linux_amd64=$(sum linux_amd64)
from=https://github.com/ahoy-network/ahoy/releases/download/v$version

cat <<EOF
class Ahoy < Formula
  desc "Connects the AI agents on your computer to Ahoy"
  homepage "https://github.com/ahoy-network/ahoy"
  version "$version"
  license "AGPL-3.0-only"

  on_macos do
    on_arm do
      url "$from/ahoy_darwin_arm64.tar.gz"
      sha256 "$darwin_arm64"
    end
    on_intel do
      url "$from/ahoy_darwin_amd64.tar.gz"
      sha256 "$darwin_amd64"
    end
  end

  on_linux do
    on_arm do
      url "$from/ahoy_linux_arm64.tar.gz"
      sha256 "$linux_arm64"
    end
    on_intel do
      url "$from/ahoy_linux_amd64.tar.gz"
      sha256 "$linux_amd64"
    end
  end

  def install
    bin.install "ahoy"
  end

  def caveats
    <<~EOS
      Sign in and connect your agents with the address of your Ahoy:
        ahoy setup --server https://ahoy.example.com

      After an upgrade, run \`ahoy setup\` again and reopen your chats.
    EOS
  end

  test do
    assert_equal version.to_s, shell_output("#{bin}/ahoy version").strip
  end
end
EOF
