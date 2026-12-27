# shellcheck shell=bash
# Builds the release of the commit checked out here.
#
#   bash .github/build.sh          prints its tag, v<version>
#   bash .github/build.sh <out>    also writes its ten files into <out>, a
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

if [ "${1:-}" = --scripts ]; then
	mkdir "$2"
	cp install.sh uninstall.sh install.ps1 uninstall.ps1 "$2"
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
	echo 1 >"$1/FORMAT"
	sums=$(cd "$1" && shasum -a 256 -- *)
	echo "$sums" >"$1/SHA256SUMS"
fi
echo "v$version"
