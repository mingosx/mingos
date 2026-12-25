#!/bin/sh
# Uninstalls mingos:
#
#   curl -fsSL https://raw.githubusercontent.com/mingosx/mingos/main/uninstall.sh | sh
#
# It runs install.sh with the argument uninstall: the latest release's
# installer takes mingos away. install.sh is fetched whole before it runs; in
# a pipe, a failed download would end as a success that removed nothing.

main() {
	script=$(curl -fsSL https://raw.githubusercontent.com/mingosx/mingos/main/install.sh) || exit
	if [ -z "$script" ]; then
		echo "install.sh came back empty; nothing was uninstalled" >&2
		exit 1
	fi
	sh -c "$script" sh uninstall
}

main
