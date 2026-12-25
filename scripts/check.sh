#!/usr/bin/env bash
# Every check of this repo, on the computer that runs it. The pre-push hook runs
# this on what is being pushed; run it yourself at any time.
#
#   scripts/check.sh         everything
#   scripts/check.sh code    formatting, vet and tests
#   scripts/check.sh board   only the board; see check-board.sh for its variables
set -uo pipefail

here=$(cd "$(dirname "$0")" && pwd)
what=${1:-all}
case $what in all | code | board) ;; *)
	echo "usage: scripts/check.sh [code|board]" >&2
	exit 2
	;;
esac
cd "$(git rev-parse --show-toplevel)" || exit 1
command -v go >/dev/null || {
	echo "ERROR: Go is not installed, so nothing was checked. See https://go.dev/dl" >&2
	exit 1
}
unset GLASSHOUSE_LEDGER # the tests must never touch a real board

failed=
step() { # step NAME COMMAND...: run it, and go on after a failure so that all are seen
	printf '== %s\n' "$1"
	"${@:2}" || failed="$failed${failed:+, }$1"
}
formatting() {
	local files
	files=$(gofmt -l .) || return 1
	[ -z "$files" ] || {
		printf 'Run gofmt on these files:\n%s\n' "$files"
		return 1
	}
}
# The race detector finds something only where code runs side by side. The audit does not,
# as long as it holds no go statement, and would take ten times as long with it.
tests() {
	local all alone='/internal/audit$' failed=
	all=$(go list ./...) || return 1
	if find internal/audit -name '*.go' ! -name '*_test.go' -exec grep -qE '^[[:space:]]*go [a-zA-Z_]' {} \; -print 2>/dev/null | grep -q .; then
		alone='^$'
	fi
	if grep -q "$alone" <<<"$all"; then
		go test $(grep "$alone" <<<"$all") || failed=1
	fi
	go test -race $(grep -v "$alone" <<<"$all") || failed=1
	[ -z "$failed" ]
}

if [ "$what" != board ]; then
	step formatting formatting
	step vet go vet ./...
	step tests tests
fi
if [ "$what" != code ]; then
	step board bash "$here/check-board.sh"
fi
if [ -n "$failed" ]; then
	echo "FAILED: $failed" >&2
	exit 1
fi
echo "All checks passed."
