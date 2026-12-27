# shellcheck shell=bash
# The release workflow's smoke test on one hosted machine (release.yml):
# README's install line for this machine's system, run as written in a fresh
# home; the installed root answers --version with the commit, by its full path
# and by its name in a new window; then README's uninstall line, and nothing of
# mingos is left there, nor in a start-up file or the user's Path.
#
#   bash .github/smoke.sh page <dir>
#                        the draft stage: the public release first, by the
#                        line as it is (0.2.0 is uninstalled again: it kept
#                        its files elsewhere, and what comes after does not
#                        know them); then, over it, the lines with their
#                        address replaced by a local server's, which serves
#                        the release in <dir>, the run's own files, its
#                        scripts among them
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
tmp=$RUNNER_TEMP/smoke-tmp # %TEMP% of the lines on Windows
mkdir -p "$home" "$tmp"

if [ "$RUNNER_OS" = Windows ]; then
	install=install.ps1 uninstall=uninstall.ps1 root=$home/Programs/mingos/mingos.exe
else
	install=install.sh uninstall=uninstall.sh root=$home/.local/bin/mingos
fi

# local_page serves the release in directory $1 on this machine, its scripts
# with that address in place of latest, and sets served, the address the lines
# get in place of main.
local_page() {
	local www=$RUNNER_TEMP/smoke-www page=http://127.0.0.1:8711 py=python3 name
	if [ "$RUNNER_OS" = Windows ]; then
		py=python
	fi
	mkdir -p "$www"
	cp -R "$1" "$www/release"
	for name in install.sh uninstall.sh install.ps1 uninstall.ps1; do
		sed "s|$latest|$page/release/|g" "$1/$name" >"$www/release/$name"
	done
	"$py" -m http.server 8711 --bind 127.0.0.1 --directory "$www" >"$RUNNER_TEMP/smoke-server.log" 2>&1 &
	trap 'kill $(jobs -p) 2>/dev/null || true' EXIT
	curl -fsS --retry 50 --retry-delay 1 --retry-connrefused -o /dev/null "$page/release/SHA256SUMS"
	served=$page/release/
}

# run runs README's line for script $1, as a person on this system pastes it.
run() {
	local line
	line=$(grep -F "$main$1 " README.md)
	line=${line//"$main"/"$served"}
	echo "$line"
	case "$RUNNER_OS" in
	Windows) USERPROFILE=$(cygpath -w "$home") LOCALAPPDATA=$(cygpath -w "$home") TEMP=$(cygpath -w "$tmp") TMP=$(cygpath -w "$tmp") powershell.exe -NoProfile -NonInteractive -Command "$line" ;;
	macOS) HOME=$home SHELL=/bin/zsh zsh -f -c "$line" ;;
	*) HOME=$home SHELL=/bin/bash bash --noprofile --norc -c "$line" ;;
	esac
}

# window runs mingos --version by name as a new window of this system would,
# with nothing of this one's environment but the home.
window() {
	case "$RUNNER_OS" in
	Windows) powershell.exe -NoProfile -NonInteractive -Command '$env:Path = [Environment]::GetEnvironmentVariable("Path", "Machine") + ";" + [Environment]::GetEnvironmentVariable("Path", "User"); mingos --version' ;;
	macOS) env -i HOME="$home" TERM=dumb /bin/zsh -lic 'mingos --version' ;;
	*) env -i HOME="$home" TERM=dumb PATH=/usr/bin:/bin /bin/bash -ic 'mingos --version' ;;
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
		if [ -e "$root" ]; then
			echo "::error::the public release's uninstall line did nothing (its script did not come?); run this again"
			exit 1
		fi
	fi
	local_page "$2"
	;;
latest) ;;
*)
	echo "::error::bash .github/smoke.sh page <dir> | bash .github/smoke.sh latest"
	exit 1
	;;
esac

tmp=$tmp-own # what the public release's lines left is not this one's
mkdir -p "$tmp"
run "$install"
version=$("$root" --version)
echo "$version"
if [[ $version != *"\"commit\":\"$COMMIT\""* ]]; then
	echo "::error::the installed root is not of $COMMIT"
	exit 1
fi
named=$(window) || true
if [[ $named != *"\"commit\":\"$COMMIT\""* ]]; then
	echo "::error::a new window does not find mingos by name: $named"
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
if [ "$RUNNER_OS" = Windows ]; then
	# Left there, every update would add another copy of the installer to the user's disk.
	left=$(cd "$tmp" && find . -name 'mingos-*' -prune)
	if [ -n "$left" ]; then
		echo "::error::the lines left in %TEMP%: $left"
		exit 1
	fi
	left=$(powershell.exe -NoProfile -NonInteractive -Command '[Environment]::GetEnvironmentVariable("Path", "User")' | grep -i mingos || true)
else
	left=$(grep -rn mingos "$home" || true)
fi
if [ -n "$left" ]; then
	echo "::error::the uninstall line left on the PATH: $left"
	exit 1
fi
echo "README's lines passed"
