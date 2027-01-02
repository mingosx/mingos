# shellcheck shell=bash
# Builds the release of the commit checked out here.
#
#   bash .github/build.sh          prints its tag, v<version>
#   bash .github/build.sh <out> [<goos>/<goarch>...]
#                                  also writes its files, for the systems given
#                                  or for all of them, into <out>, a directory
#                                  that is not there yet, outside the checkout:
#                                  a file of its own in there would mark the
#                                  programs as built from a changed tree
#
# The names and SHA256SUMS are the release format's, which the installer reads
# (components/install/internal/release).
set -euo pipefail
export LC_ALL=C CGO_ENABLED=0

version=$(sed -n 's/^const Version = "\([0-9.]*\)"$/\1/p' shared/cli/cli.go)
if [ -z "$version" ]; then
	echo "::error::shared/cli/cli.go gives no Version" >&2
	exit 1
fi

if [ $# -gt 0 ]; then
	out=$1
	shift
	[ $# -gt 0 ] || set -- darwin/arm64 linux/amd64 linux/arm64 windows/amd64
	mkdir "$out"
	programs=$(go list -f '{{if eq .Name "main"}}{{.ImportPath}}{{end}}' ./...)
	modules=
	for system in "$@"; do
		export GOOS=${system%/*} GOARCH=${system#*/}
		ext=
		if [ "$GOOS" = windows ]; then
			ext=.exe
		fi
		for program in $programs; do
			file=$out/${program##*/}_${GOOS}_$GOARCH$ext
			go build -trimpath -buildvcs=true -o "$file" "$program"
			# Why: shared/cli/sys_windows.go. No hosted machine would show it missing.
			if [ "$GOOS" = windows ] && ! grep -q 'level="asInvoker"' "$file"; then
				echo "::error::$program has no manifest saying asInvoker: does it import shared/cli?" >&2
				exit 1
			fi
		done
		# Only of the systems built: a module another system alone uses may not
		# have been downloaded.
		modules+=$(go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' $programs)$'\n'
	done
	# The licenses of the modules in the programs: they ask to go wherever a
	# copy goes. Git Bash lists no directory spelled with backslashes.
	sort -u <<<"$modules" | while read -r module version dir; do
		[ -n "$module" ] || continue
		printf '== %s %s\n\n' "$module" "$version"
		cat "${dir//\\//}"/LICENSE*
		echo
	done >"$out/LICENSES.txt"
	cp install.sh install.ps1 uninstall.sh uninstall.ps1 "$out"
	sums=$(cd "$out" && sha256sum -- * | sed 's/ \*/  /') # Git Bash marks every file with a *
	echo "$sums" >"$out/SHA256SUMS"
fi
echo "v$version"
