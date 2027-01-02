#!/bin/sh
# Uninstalls mingos:
#
#   curl -fsSL https://github.com/mingosx/mingos/releases/latest/download/uninstall.sh | sh
#
# It runs install.sh with the argument uninstall, followed by the words this
# script is given: the latest release's installer takes mingos away, or only
# the components those words name. install.sh is fetched whole before it runs;
# in a pipe, a failed download would end as a success that removed nothing.

main() {
	if ! script=$(curl -fsSL https://github.com/mingosx/mingos/releases/latest/download/install.sh) || [ -z "$script" ]; then
		echo "The download broke off. Paste the same line again." >&2
		exit 1
	fi
	sh -c "$script" sh uninstall "$@"
}

main "$@"
