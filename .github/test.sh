# shellcheck shell=bash
# The one judge of a test run, in the merge queue (ci.yml), before a release
# (release.yml) and before a push (AGENTS.md): red when go test is, when a
# test was skipped, a subtest too, and when none passed — go test alone
# answers 0 to the last two.
#
#   bash .github/test.sh [<go test's arguments>]
#
# It runs in the current directory, on the whole tree when given nothing. It
# starts with macOS's bash 3.2 and Git Bash on Windows too.
set -euo pipefail

[ $# -gt 0 ] || set -- ./...

# go test's own result, a kill included, reaches the exit code through
# pipefail. A skip counts wherever it stands on a line: after output that
# ended without a newline, or indented, a subtest's.
go test -v -shuffle=on -timeout=15m "$@" | LC_ALL=C awk '
	{ print }
	/--- SKIP: / { skipped++ }
	/^--- PASS: / { passed++ }
	END {
		if (skipped) print "::error::" skipped " skipped: a test that did not run proves nothing"
		if (!passed) print "::error::no test passed"
		exit skipped || !passed
	}'
