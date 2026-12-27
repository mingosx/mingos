# shellcheck shell=bash
# The release workflow's smoke test on one hosted machine (release.yml):
# README's install line for this machine's system, run as written in a fresh
# home; the installed root answers --version with the commit; then README's
# uninstall line, and nothing of mingos is left there.
#
#   bash .github/smoke.sh page <dir>
#                        the draft stage: the public release first, by the
#                        line as it is (0.2.0 is uninstalled again: it kept
#                        its files elsewhere, and what comes after does not
#                        know them); then, over it, the lines and this
#                        checkout's scripts, their two addresses replaced by
#                        a local server's; it serves the scripts and the
#                        release in <dir>, the run's own files
#   bash .github/smoke.sh latest
#                        the publish stage: the lines as they are
#
# COMMIT is the commit the release is of. Runs in bash: Git Bash on Windows,
# which hands the lines to Windows PowerShell 5.1 (powershell.exe), what
# every customer's Windows has.
set -euo pipefail

mode=$1
: "${COMMIT:?COMMIT names the commit of the release}"
main=https://raw.githubusercontent.com/mingosx/mingos/main/
latest=https://github.com/mingosx/mingos/releases/latest/download/
home=$RUNNER_TEMP/smoke-home
mkdir -p "$home"

if [ "$RUNNER_OS" = Windows ]; then
	install=install.ps1 uninstall=uninstall.ps1 root=$home/Programs/mingos/mingos.exe
else
	install=install.sh uninstall=uninstall.sh root=$home/.local/bin/mingos
fi

# local_page serves the scripts and the release in directory $1 on this
# machine, and sets served, the address the lines get in place of main.
local_page() {
	local www=$RUNNER_TEMP/smoke-www page=http://127.0.0.1:8711 py=python3 name
	if [ "$RUNNER_OS" = Windows ]; then
		py=python
	fi
	mkdir -p "$www/main"
	cp -R "$1" "$www/release"
	for name in install.sh uninstall.sh install.ps1 uninstall.ps1; do
		sed -e "s|$main|$page/main/|g" -e "s|$latest|$page/release/|g" "$name" >"$www/main/$name"
	done
	"$py" -m http.server 8711 --bind 127.0.0.1 --directory "$www" >"$RUNNER_TEMP/smoke-server.log" 2>&1 &
	trap 'kill $(jobs -p) 2>/dev/null || true' EXIT
	curl -fsS --retry 50 --retry-delay 1 --retry-connrefused -o /dev/null "$page/release/SHA256SUMS"
	served=$page/main/
}

# run runs README's line for script $1, as a person on this system pastes it.
run() {
	local line
	line=$(grep -F "$main$1 " README.md)
	line=${line//"$main"/"$served"}
	echo "$line"
	case "$RUNNER_OS" in
	Windows) USERPROFILE=$(cygpath -w "$home") LOCALAPPDATA=$(cygpath -w "$home") powershell.exe -NoProfile -NonInteractive -Command "$line" ;;
	macOS) HOME=$home zsh -f -c "$line" ;;
	*) HOME=$home bash --noprofile --norc -c "$line" ;;
	esac
}

served=$main
case "$mode" in
page)
	# The line ends well even when its script did not come (the shell's
	# pipe): only the root's answer says the public release is there.
	run "$install"
	public=$("$root" --version)
	echo "$public"
	# To be deleted once a later version is the public one.
	if [[ $public == *'"version":"0.2.0"'* ]]; then
		run "$uninstall"
	fi
	local_page "$2"
	;;
latest) ;;
*)
	echo "::error::bash .github/smoke.sh page <dir> | bash .github/smoke.sh latest"
	exit 1
	;;
esac

run "$install"
version=$("$root" --version)
echo "$version"
if [[ $version != *"\"commit\":\"$COMMIT\""* ]]; then
	echo "::error::the installed root is not of $COMMIT"
	exit 1
fi
# What looks for leftovers below looks in the right home only if this is there.
if [ ! -f "$home/.mingos/bin/install.json" ]; then
	echo "::error::the install line put no .mingos/bin/install.json into $home"
	exit 1
fi
run "$uninstall"
left=$(cd "$home" && find . -name '*mingos*')
if [ -n "$left" ]; then
	echo "::error::the uninstall line left $left"
	exit 1
fi
echo "README's lines passed"
