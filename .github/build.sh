# shellcheck shell=bash
# Builds the release of the commit checked out here.
#
#   bash .github/build.sh          prints its tag, v<version>
#   bash .github/build.sh <out>    also writes its ten files into <out>, a
#                                  directory that is not there yet, outside
#                                  the checkout: a file of its own in there
#                                  would mark the programs as built from a
#                                  changed tree
#
# The names, FORMAT and SHA256SUMS are the release format's, which the
# installer reads (install/internal/release).
set -euo pipefail
export LC_ALL=C CGO_ENABLED=0

version_of() { sed -n 's/^const version = "\([0-9.]*\)"$/\1/p' "$1/main.go"; }
version=$(version_of root/cmd/mingos)
if [ -z "$version" ] || [ "$version" != "$(version_of install/cmd/mingos-install)" ]; then
	echo "::error::root/cmd/mingos and install/cmd/mingos-install do not carry one version" >&2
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
