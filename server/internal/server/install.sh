#!/bin/sh
# Installs the ahoy program for this user, signs in and connects the agents of
# this computer. It needs no administrator and changes no shell configuration.
# Its options are those of `ahoy setup`: `… | sh -s -- --yes` asks nothing.
#
#   AHOY_INSTALL_DIR   where to put it (~/.local/bin)
#   AHOY_RELEASES      where to download it from
set -eu

# Everything is in a function, so half a download runs nothing.
main() {
	server=@SERVER@
	releases=${AHOY_RELEASES:-https://github.com/ahoy-network/ahoy/releases}
	dir=${AHOY_INSTALL_DIR:-$HOME/.local/bin}
	case $releases in
	https://* | http://localhost:* | http://127.0.0.1:*) ;;
	*) fail "AHOY_RELEASES has to be an https address" ;;
	esac

	case $(uname -s) in
	Darwin) os=darwin ;;
	Linux) os=linux ;;
	MINGW* | MSYS* | CYGWIN*) fail "on Windows, run this in PowerShell: irm $server/install.ps1 | iex" ;;
	*) fail "ahoy runs on macOS, Linux and Windows" ;;
	esac
	case $(uname -m) in
	x86_64 | amd64) arch=amd64 ;;
	arm64 | aarch64) arch=arm64 ;;
	*) fail "there is no ahoy for a $(uname -m) processor" ;;
	esac
	# A terminal that runs under Rosetta says it is an Intel one.
	if [ "$os" = darwin ] && [ "$(sysctl -n sysctl.proc_translated 2>/dev/null || true)" = 1 ]; then
		arch=arm64
	fi

	tmp=$(mktemp -d)
	trap 'rm -rf "$tmp"' EXIT
	trap 'exit 1' HUP INT TERM
	pack=ahoy_${os}_${arch}.tar.gz

	echo "Downloading ahoy…"
	download "$releases/latest/download/checksums.txt" "$tmp/checksums.txt"
	download "$releases/latest/download/$pack" "$tmp/$pack"
	want=$(awk -v name="$pack" '$2 == name { print $1 }' "$tmp/checksums.txt")
	if [ -z "$want" ] || [ "$(checksum "$tmp/$pack")" != "$want" ]; then
		fail "the download is damaged; nothing was installed"
	fi
	tar -xzf "$tmp/$pack" -C "$tmp" ahoy

	# It is moved into place in one step: an open chat may be running it.
	mkdir -p "$dir"
	cp "$tmp/ahoy" "$dir/.ahoy.new"
	chmod 755 "$dir/.ahoy.new"
	mv -f "$dir/.ahoy.new" "$dir/ahoy"
	echo "Installed ahoy $("$dir/ahoy" version) in $dir"

	ahoy=ahoy
	if [ "$(command -v ahoy || true)" != "$dir/ahoy" ]; then
		ahoy=$dir/ahoy
		echo "Your agents will find it there. To run it by its name, put $dir first in your PATH."
	fi
	echo

	# The script comes through the standard input, so questions go to the terminal.
	# With --yes there are none, and an agent, which has no terminal, can run it.
	answers=/dev/tty
	for option in "$@"; do
		case $option in --yes | -yes) answers=/dev/null ;; esac
	done
	if ! (: <"$answers") 2>/dev/null; then
		echo "To sign in and connect your agents, run:"
		echo "  $ahoy setup --server $server"
		return
	fi
	if ! "$dir/ahoy" setup --server "$server" "$@" <"$answers"; then
		echo
		echo "ahoy is installed. To go on later, run:"
		echo "  $ahoy setup --server $server"
		exit 1
	fi
}

fail() {
	echo "ahoy: $1" >&2
	exit 1
}

download() {
	if command -v curl >/dev/null; then
		curl -fsSL --retry 2 -o "$2" "$1" || fail "$1 cannot be downloaded"
	elif command -v wget >/dev/null; then
		wget -qO "$2" "$1" || fail "$1 cannot be downloaded"
	else
		fail "it needs curl or wget"
	fi
}

checksum() {
	if command -v sha256sum >/dev/null; then
		sha256sum "$1" | cut -d ' ' -f 1
	else
		shasum -a 256 "$1" | cut -d ' ' -f 1
	fi
}

main "$@"
