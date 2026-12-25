#!/bin/sh
# Installs mingos from the latest release, or updates it:
#
#   curl -fsSL https://raw.githubusercontent.com/mingosx/mingos/main/install.sh | sh
#
# It downloads this system's files of the release into a temporary directory
# and starts the installer among them, which checks them and puts them in
# place. With the argument uninstall (uninstall.sh) the installer takes mingos
# away instead. Everything is in main, called on the last line: a script cut
# short runs nothing.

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
	curl -fsSL -o "$dir/SHA256SUMS" "${page}SHA256SUMS"
	for name in FORMAT $(sed -n "s/^[0-9a-f]* [ *]\(.*_$system\)\$/\1/p" "$dir/SHA256SUMS"); do
		curl -fsSL -o "$dir/$name" "$page$name"
	done

	[ $# -gt 0 ] || set -- install --from "$dir"
	chmod +x "$dir/mingos-install_$system"
	"$dir/mingos-install_$system" "$@"
}

main "$@"
