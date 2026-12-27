# shellcheck shell=bash
# Builds the release of the commit checked out here.
#
#   bash .github/build.sh          prints its tag, v<version>
#   bash .github/build.sh <out>    also writes its fourteen files into <out>, a
#                                  directory that is not there yet, outside
#                                  the checkout: a file of its own in there
#                                  would mark the programs as built from a
#                                  changed tree
#   bash .github/build.sh --scripts <dir>
#                                  writes only the four scripts of the
#                                  release into <dir>, a directory that is
#                                  not there yet
#
# The names, FORMAT and SHA256SUMS are the release format's, which the
# installer reads (install/internal/release).
set -euo pipefail
export LC_ALL=C CGO_ENABLED=0

# scripts writes the scripts into directory $1: the install scripts as they
# are, and as uninstall scripts the same with the one line replaced that says
# what the installer does. So an uninstall fetches no second script, as the
# ones at the root do for older READMEs and skills.
scripts() {
	cp install.sh install.ps1 "$1"
	# shellcheck disable=SC2016 # the script's own variables
	uninstalling install.sh '[ $# -gt 0 ] || set -- install --from "$dir"' 'set -- uninstall' >"$1/uninstall.sh"
	uninstalling install.ps1 "\$words = @('install', '--from', \$dir)" "\$words = @('uninstall')" >"$1/uninstall.ps1"
}

# uninstalling prints script $1 with $2 replaced by $3. It stops when $2 is
# not there: unchanged, the uninstall script would install.
uninstalling() {
	local text
	text=$(cat "$1")
	if [[ $text != *"$2"* ]]; then
		echo "::error::$1 does not hold $2: no uninstall script can be made of it" >&2
		exit 1
	fi
	echo "${text/"$2"/$3}"
}

if [ "${1:-}" = --scripts ]; then
	mkdir "$2"
	scripts "$2"
	exit
fi

version=$(sed -n 's/^const Version = "\([0-9.]*\)"$/\1/p' shared/cli/cli.go)
if [ -z "$version" ]; then
	echo "::error::shared/cli/cli.go gives no Version" >&2
	exit 1
fi

if [ $# -gt 0 ]; then
	mkdir "$1"
	for system in darwin/arm64 linux/amd64 linux/arm64 windows/amd64; do
		export GOOS=${system%/*} GOARCH=${system#*/}
		ext=
		if [ "$GOOS" = windows ]; then
			ext=.exe
		fi
		for program in root/cmd/mingos install/cmd/mingos-install; do
			go build -trimpath -buildvcs=true -o "$1/${program##*/}_${GOOS}_$GOARCH$ext" "./$program"
		done
	done
	scripts "$1"
	echo 1 >"$1/FORMAT"
	sums=$(cd "$1" && shasum -a 256 -- *)
	echo "$sums" >"$1/SHA256SUMS"
fi
echo "v$version"
