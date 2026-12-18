# shellcheck shell=bash
# The release workflow's smoke test on one hosted machine (release.yml):
# README's steps for this machine's system, run as written — the install
# block, then the check of where the files come from — into a fresh home;
# then the installed root answers --version with the commit, and is
# uninstalled.
#
# A plain file, not an executable one: started as bash .github/smoke.sh
# (the verdict's copy on Windows loses a file's executable bit; AGENTS.md).
#
#   bash .github/smoke.sh page <dir>
#                        the draft stage: README's download address is
#                        replaced by a local server of <dir>, the run's own
#                        files (the same bytes as the draft's); and once more
#                        with one byte of the installer changed, which must
#                        fail before installing, and fail its check
#   bash .github/smoke.sh latest
#                        the publish stage: README's steps as they are,
#                        from the release page; and gh release verify
#
# COMMIT is the commit the release is of; GH_TOKEN the run's token (the
# checks read attestations). Runs in bash: Git Bash on Windows, which hands
# README's PowerShell blocks to Windows PowerShell 5.1 (powershell.exe),
# what every customer's Windows has; a failure there is a throw, which
# ends a -File run with exit code 1.
set -euo pipefail

mode=$1
readme=README.md
latest='https://github.com/mingosx/mingos/releases/latest/download/'
: "${COMMIT:?COMMIT names the commit of the release}"

case "$RUNNER_OS-$RUNNER_ARCH" in
macOS-ARM64) label='macOS (Apple silicon)' plat=darwin_arm64 exe='' fence=sh ;;
Linux-X64) label='Linux (x86-64)' plat=linux_amd64 exe='' fence=sh ;;
Linux-ARM64) label='Linux (ARM64)' plat=linux_arm64 exe='' fence=sh ;;
Windows-X64) label='Windows (x86-64)' plat=windows_amd64 exe=.exe fence=powershell ;;
*)
	echo "::error::README has no install section for $RUNNER_OS $RUNNER_ARCH"
	exit 1
	;;
esac

# block prints the first fenced block of kind fence after the first line of
# README starting with $1.
block() {
	awk -v start="$1" -v open='```'"$fence" 'index($0, start) == 1 { f = 1 } f && $0 == open { g = 1; next } g && $0 == "```" { exit } g' "$readme"
}

install_block=$(block "$label")
check_block=$(block '## Check where the files come from')
for b in install_block check_block; do
	if [ -z "${!b}" ]; then
		echo "::error::README holds no $fence block for $b ($label)"
		exit 1
	fi
done

py=python3
if [ "$RUNNER_OS" = Windows ]; then
	py=python
fi

# run runs README text $2 for a fresh home $1, its download address
# replaced by $3 ("" keeps it), as a person on this system pastes it.
run() {
	local home=$1 text=$2 prefix=$3
	if [ -n "$prefix" ]; then
		text=${text//"$latest"/"$prefix"}
	fi
	mkdir -p "$home"
	if [ "$RUNNER_OS" = Windows ]; then
		printf '%s\n' "$text" >"$home/step.ps1"
		LOCALAPPDATA=$(cygpath -w "$home") powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -File "$(cygpath -w "$home/step.ps1")"
	elif [ "$RUNNER_OS" = macOS ]; then
		HOME=$home zsh -f -c "$text"
	else
		HOME=$home bash --noprofile --norc -c "$text"
	fi
}

# root is where the installer puts the root for the home $1.
root() {
	if [ "$RUNNER_OS" = Windows ]; then
		printf '%s\n' "$1/Programs/mingos/mingos.exe"
	else
		printf '%s\n' "$1/.local/bin/mingos"
	fi
}

# installed checks the root of home $1 answers --version with COMMIT, and
# uninstalls it: through the root on macOS and Linux; on Windows with the
# installer of the download directory — the root and the installed
# installer would both be running there, and Windows deletes no program
# that runs (the uninstall gap AGENTS.md records).
installed() {
	local r
	r=$(root "$1")
	"$r" --version >"$1/version.json"
	cat "$1/version.json"
	grep -q "\"commit\":\"$COMMIT\"" "$1/version.json" || {
		echo "::error::the installed root is not of $COMMIT"
		exit 1
	}
	if [ "$RUNNER_OS" = Windows ]; then
		local download
		# shellcheck disable=SC2016 # $HOME is PowerShell's, read by the same powershell.exe as the block
		download=$(cygpath -u "$(powershell.exe -NoProfile -NonInteractive -Command '[Console]::Write($HOME)')")/mingos-download
		LOCALAPPDATA=$(cygpath -w "$1") "$download/mingos-install_$plat$exe" uninstall
	else
		HOME=$1 "$r" uninstall
	fi
	if [ -e "$r" ]; then
		echo "::error::uninstall left the root at $r"
		exit 1
	fi
}

home=$RUNNER_TEMP/smoke-home
case "$mode" in
page)
	dir=$2
	trap 'kill $(jobs -p) 2>/dev/null || true' EXIT
	# serve serves directory $1 on port $2 in the background.
	serve() {
		"$py" -m http.server "$2" --bind 127.0.0.1 --directory "$1" >"$RUNNER_TEMP/server-$2.log" 2>&1 &
		for _ in $(seq 50); do
			if curl -fs -o /dev/null "http://127.0.0.1:$2/SHA256SUMS"; then
				return 0
			fi
			sleep 0.2
		done
		echo "::error::the local page on port $2 did not come up"
		exit 1
	}
	serve "$dir" 8711
	run "$home" "$install_block" 'http://127.0.0.1:8711/'
	run "$home" "$check_block" ''
	installed "$home"

	# One byte of this system's installer changed, SHA256SUMS as it was.
	bad=$RUNNER_TEMP/smoke-page-changed
	cp -R "$dir" "$bad"
	"$py" -c 'import sys; p = sys.argv[1]; b = bytearray(open(p, "rb").read()); b[-1] ^= 1; open(p, "wb").write(b)' "$bad/mingos-install_$plat$exe"
	serve "$bad" 8712
	changed=$RUNNER_TEMP/smoke-home-changed
	if run "$changed" "$install_block" 'http://127.0.0.1:8712/'; then
		echo "::error::README's install steps went through with a changed byte"
		exit 1
	fi
	if [ -e "$(root "$changed")" ]; then
		echo "::error::README's install steps installed a changed release"
		exit 1
	fi
	if gh attestation verify "$bad/mingos-install_$plat$exe" --repo mingosx/mingos --signer-workflow mingosx/mingos/.github/workflows/release.yml; then
		echo "::error::a file changed in one byte passed the attestation check"
		exit 1
	fi
	;;
latest)
	run "$home" "$install_block" ''
	run "$home" "$check_block" ''
	installed "$home"
	gh release verify --repo mingosx/mingos
	;;
*)
	echo "::error::bash .github/smoke.sh page <dir> | bash .github/smoke.sh latest"
	exit 1
	;;
esac
echo "README's steps for $label passed"
