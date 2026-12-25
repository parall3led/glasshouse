#!/usr/bin/env bash
# Checks that the board in HEAD is intact and only adds to the board that was
# there before. Git history held by GitHub is the outside witness here.
#
# Input comes from environment variables, all optional:
#   PR_BASE         commit a pull request will merge into
#   BEFORE          commit the branch pointed at before this push (all zeros if new)
#   DEFAULT_BRANCH  the repository's main branch
#   BRANCH          the branch being pushed
#   BOARD           path of the ledger (default ledger/build.jsonl)
#   GLASSHOUSE_BIN  a built glasshouse program (default: build one)
#
# Limits: it uses the checker from the commit under test, so someone who can
# change this script can disarm it. A rewrite stays red until the old board is put
# back, because every board in the branch's own history is compared. But a force
# push can also remove that history; then only the check for that push sees it, and
# "git push --no-verify" skips that. Block force pushes on GitHub.
set -euo pipefail
export GIT_NO_REPLACE_OBJECTS=1 GIT_GRAFT_FILE=/dev/null/none # look at what Git would send

BOARD=${BOARD:-ledger/build.jsonl}
cd "$(git rev-parse --show-toplevel)"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

say() { printf '%s\n' "$*"; }
warn() { if [ -n "${GITHUB_ACTIONS:-}" ]; then say "::warning::$*"; else say "WARNING: $*"; fi; }
fail() { if [ -n "${GITHUB_ACTIONS:-}" ]; then say "::error::$*"; else say "ERROR: $*"; fi; exit 1; }
is_sha() { [[ $1 =~ ^([0-9a-f]{40}|[0-9a-f]{64})$ ]]; }
is_commit() { git cat-file -e "$1^{commit}" 2>/dev/null; }
has_board() { git cat-file -e "$1:$BOARD" 2>/dev/null; }

if [ -z "${GLASSHOUSE_BIN:-}" ]; then
	GLASSHOUSE_BIN=$tmp/glasshouse
	go build -o "$GLASSHOUSE_BIN" ./cmd/glasshouse
fi
# Judge what is committed, not what happens to be on disk.
has_board HEAD || fail "There is no board at $BOARD in this commit. It was deleted, moved or never added."
git show "HEAD:$BOARD" >"$tmp/now.jsonl"
export GLASSHOUSE_LEDGER=$tmp/now.jsonl

compare() { # compare COMMIT: the board in HEAD must extend the one in COMMIT
	git show "$1:$BOARD" >"$tmp/old.jsonl" || fail "The board in commit $1 cannot be read."
	say "Comparing with the board in commit $1."
	"$GLASSHOUSE_BIN" verify -extends "$tmp/old.jsonl" ||
		fail "The board is damaged, or is not the board in commit $1 plus new messages. See the reason above. To repair it, run: git checkout $1 -- $BOARD. Then add what is missing as new messages and commit."
}

# compare_history COMMIT: compare with every board in COMMIT's history. Succeeds
# only if there was at least one.
compare_history() {
	local c found=1
	git rev-list --full-history "$1" -- "$BOARD" >"$tmp/commits" || fail "The history of $1 cannot be read."
	while read -r c; do
		if has_board "$c"; then
			compare "$c"
			found=0
		fi
	done <"$tmp/commits"
	return $found
}

base=
if [ -n "${PR_BASE:-}" ]; then
	base=$PR_BASE
	{ is_sha "$base" && is_commit "$base"; } || fail "The commit this pull request is based on ($base) cannot be found, so nothing can be compared."
elif [ -n "${BEFORE:-}" ] && ! [[ $BEFORE =~ ^0+$ ]]; then
	base=$BEFORE
	is_sha "$base" || fail "The previous commit is not a valid commit name, so nothing can be compared."
	if ! is_commit "$base"; then
		# After a force push the old commit is on no branch, but GitHub usually still has it.
		git fetch --quiet --no-tags origin "$base" || true
	fi
	is_commit "$base" || fail "History was replaced by a force push, and the previous commit $base cannot be fetched. The old board cannot be compared, so this is treated as a failure."
	git merge-base --is-ancestor "$base" HEAD || warn "This push replaced history (a force push). The board is still compared with the one it replaced, in commit $base."
elif [ -n "${DEFAULT_BRANCH:-}" ] && [ "${BRANCH:-}" != "$DEFAULT_BRANCH" ] && is_commit "refs/remotes/origin/$DEFAULT_BRANCH"; then
	say "This branch is new, so it is compared with the point where it left $DEFAULT_BRANCH."
	base=$(git merge-base HEAD "refs/remotes/origin/$DEFAULT_BRANCH") || {
		base=
		warn "This new branch shares no history with $DEFAULT_BRANCH."
	}
fi

if [ -n "$base" ] && has_board "$base"; then
	compare "$base"
	# An earlier push may never have been checked, and a message may have been added and
	# taken back in the commits since, so compare every board in the whole history.
	compare_history HEAD
elif [ -n "$base" ] && compare_history "$base"; then
	warn "The board was missing just before this change. It was compared with every earlier version instead."
elif [ -z "$base" ] && compare_history HEAD; then
	warn "There is no earlier push to compare with, so the board was only checked against this branch's own history, which its author could have rewritten."
else
	warn "No earlier board exists, so this one is accepted as new. Nothing outside it vouches for its contents."
	: >"$tmp/none.jsonl"
	"$GLASSHOUSE_BIN" verify -extends "$tmp/none.jsonl" -allow-new || fail "The board is damaged. See the reason above."
fi
say "Board check passed."
