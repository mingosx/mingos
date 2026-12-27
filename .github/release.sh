# shellcheck shell=bash
# What release.yml asks of GitHub. gh takes its token from GH_TOKEN.
#
#   bash .github/release.sh unused <tag>
#                        stops unless GitHub says there is no such tag
#   bash .github/release.sh draft <tag> <commit> <dir>
#                        makes the draft of the files in <dir>, in place
#                        of any older draft of the tag, and prints its id,
#                        its list and the list's fingerprint once GitHub
#                        holds what <dir> does
#   bash .github/release.sh publish <id> <fingerprint>
#                        makes that draft public if its list still has that
#                        fingerprint; on a release public already it only
#                        reads
#
# The list is what the repository's owner is shown and says yes to: a line with
# the tag, the commit and whether it is a prerelease, then each file's
# fingerprint and name. A draft whose tag or commit was changed since has
# another list.
set -euo pipefail
export LC_ALL=C

repo=mingosx/mingos

fail() {
	echo "::error::$*" >&2
	exit 1
}

fingerprint() { sha256sum <<<"$1" | cut -d ' ' -f 1; }

# list prints the list of release $1 as GitHub holds it.
list() {
	gh api "repos/$repo/releases/$1" --jq '
		"\(.tag_name) \(.target_commitish) prerelease=\(.prerelease)",
		(.assets | sort_by(.name)[] | "\(.digest)  \(.name)")'
}

# state prints whether release $1 is a draft, and what is only told.
state() {
	gh api "repos/$repo/releases/$1" --jq '"draft=\(.draft) immutable=\(.immutable) \(.html_url)"'
}

unused() {
	local answer=0
	git ls-remote --exit-code "https://github.com/$repo" "refs/tags/$1" || answer=$?
	case $answer in
	2) echo "$1 is free" ;;
	0) fail "$1 is taken: raise Version in shared/cli/cli.go" ;;
	*) fail "whether $1 is taken could not be read (git exited $answer)" ;;
	esac
}

draft() {
	local tag=$1 commit=$2 dir=$3 old id want got notes
	old=$(gh api --paginate "repos/$repo/releases?per_page=100" --jq ".[] | select(.draft and .tag_name == \"$tag\") | .id")
	for id in $old; do
		gh api --method DELETE "repos/$repo/releases/$id"
	done
	notes="mingos $tag, built from commit $commit by this repository's release workflow.

Every file comes with an attestation of the repository, workflow and commit it was built from. How to install, update and uninstall mingos: README, https://github.com/$repo#readme

mingos ${tag}，由本仓库的发版工作流从提交 $commit 编出。每个文件都带来源证明（哪个仓库、哪个工作流、哪个提交编出）。怎么装、更新、卸载，见 README：https://github.com/$repo/blob/main/README.zh-CN.md"
	id=$(gh api --method POST "repos/$repo/releases" -f tag_name="$tag" -f target_commitish="$commit" \
		-f name="$tag" -f body="$notes" -F draft=true -F prerelease=false --jq .id)
	gh release upload "$tag" --repo "$repo" -- "$dir"/*
	want="$tag $commit prerelease=false
$(cd "$dir" && sha256sum -- * | sed 's/^/sha256:/')"
	got=$(list "$id")
	if [ "$got" != "$want" ]; then
		diff <(echo "$want") <(echo "$got") || true
		fail "draft $id does not hold what $dir does; run the draft stage again"
	fi
	echo "$got"
	echo "draft_id=$id"
	echo "fingerprint=$(fingerprint "$got")"
}

publish() {
	local id=$1 want=$2 shown got now tag commit
	shown=$(list "$id")
	echo "$shown"
	got=$(fingerprint "$shown")
	[ "$got" = "$want" ] || fail "release $id has the fingerprint $got, given was '$want': nothing was written"
	read -r tag commit _ <<<"$shown"
	now=$(state "$id")
	case $now in
	draft=true*)
		gh api --method PATCH "repos/$repo/releases/$id" -f tag_name="$tag" -F draft=false -f make_latest=true --silent
		now=$(state "$id")
		;;
	*) echo "public already: nothing is written" ;;
	esac
	echo "$now"
	[[ $now == draft=false* ]] || fail "release $id does not read back public"
	echo "commit=$commit" >>"${GITHUB_OUTPUT:-/dev/null}"
}

case ${1:-} in
unused | draft | publish) "$@" ;;
*) fail "bash .github/release.sh unused <tag> | draft <tag> <commit> <dir> | publish <id> <fingerprint>" ;;
esac
