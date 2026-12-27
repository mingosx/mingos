#!/bin/sh
# Installs mingos from the latest release, or updates it:
#
#   curl -fsSL https://github.com/mingosx/mingos/releases/latest/download/install.sh | sh
#
# It downloads this system's files of the release into a temporary directory
# and starts the installer among them, which checks them and puts them in
# place. With the argument uninstall (uninstall.sh) the installer takes mingos
# away instead; the uninstall.sh of a release is this script with one line
# replaced (.github/build.sh), so what it says must fit both. Everything is in
# main, called on the last line: a script cut short runs nothing.

# fetch downloads the release's file $1.
fetch() {
	curl -fsSL -o "$dir/$1" "$page$1" && return
	echo "The download broke off. Paste the same line again." >&2
	exit 1
}

main() {
	set -eu
	system=$(uname -sm)
	# In a terminal translated for Intel, uname calls Apple silicon x86_64.
	if [ "$(/usr/sbin/sysctl -n hw.optional.arm64 2>/dev/null)" = 1 ]; then
		system='Darwin arm64'
	fi
	case $system in
	'Darwin arm64') system=darwin_arm64 ;;
	'Linux x86_64') system=linux_amd64 ;;
	'Linux aarch64') system=linux_arm64 ;;
	*)
		echo "mingos has no release for this system ($system)" >&2
		exit 1
		;;
	esac

	page=https://github.com/mingosx/mingos/releases/latest/download/
	dir=$(mktemp -d "${TMPDIR:-/tmp}/mingos.XXXXXX")
	trap 'rm -rf "$dir"' EXIT
	trap 'exit 1' HUP INT TERM
	echo "Downloading mingos, about 10 MB" >&2
	fetch SHA256SUMS
	# A bare name belongs to every system: 0.2.0 lists such a file, and its installer refuses a release without it.
	for name in $(sed -nE "s/^[0-9a-f]+ [ *]([^_.]+|.*_$system)\$/\1/p" "$dir/SHA256SUMS"); do
		fetch "$name"
	done

	[ $# -gt 0 ] || set -- install --from "$dir"
	chmod +x "$dir/mingos-install_$system"
	set +e # under -e, the sh of macOS makes 1 of the 126 of a program it cannot start
	"$dir/mingos-install_$system" "$@"
	code=$?
	if [ $code -eq 126 ]; then
		echo "Programs may not run in $dir. Set TMPDIR to a directory where they may (export TMPDIR=...), then paste the same line again." >&2
	fi
	exit $code
}

main "$@"
