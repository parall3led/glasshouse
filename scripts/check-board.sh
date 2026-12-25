#!/usr/bin/env bash
# Checks that the board in a commit is intact and only adds to the board that was
# there before. Git history held by GitHub is the outside witness here.
#
# Input comes from environment variables, all optional:
#   PR_BASE         commit a pull request will merge into
#   BEFORE          commit the branch pointed at before this push (all zeros if new)
#   DEFAULT_BRANCH  the repository's main branch
#   BRANCH          the branch being pushed
#   BOARD           path of the ledger (default ledger/build.jsonl)
#   GLASSHOUSE_BIN  a built glasshouse program (default: build one)
#   CHECK_COMMIT    the commit to judge (default: the one checked out)
#
# Limits: it uses the checker from the commit under test, so someone who can
# change this script can disarm it. A rewrite that was pushed unchecked stays red
# until the old board is put back, because the branch is followed from its first
# commit. There are two exceptions. A force push can remove that history; then only the
# check for that push sees it, and "git push --no-verify" skips that. And a rewrite of
# later messages that came in by an unchecked merge looks like a branch that posted on
# a copy of its own; it only draws a warning. Block force pushes on GitHub.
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
now=$(git rev-parse --verify --quiet "${CHECK_COMMIT:-HEAD}^{commit}") || fail "There is no commit ${CHECK_COMMIT:-HEAD}."
has_board "$now" || fail "There is no board at $BOARD in this commit. It was deleted, moved or never added."
git show "$now:$BOARD" >"$tmp/now.jsonl"
export GLASSHOUSE_LEDGER=$tmp/now.jsonl

extends() { # extends OLD NEW: file NEW is board OLD plus new messages, and intact
	GLASSHOUSE_LEDGER=$2 "$GLASSHOUSE_BIN" verify -extends "$1" >/dev/null 2>&1
}

# load COMMIT: put its board in board.jsonl. Fails if it has none, or an empty one.
load() {
	has_board "$1" || return 1
	git show "$1:$BOARD" >"$tmp/board.jsonl" || fail "The board in commit $1 cannot be read."
	[ -s "$tmp/board.jsonl" ]
}

# The true board is found by walking the branch from its first commit. A board that
# continues the last true one takes its place. Any other was rewritten, or lost messages,
# and is passed over, so that a rewrite never becomes the measure for what follows.
truth=
walk() { # walk REVISIONS...: follow the board through these commits, up to but not the one judged
	local c
	git rev-list --first-parent --reverse "$@" -- "$BOARD" >"$tmp/commits" || fail "The history of $1 cannot be read."
	while read -r c; do
		{ [ "$c" != "$now" ] && load "$c"; } || continue
		if [ -z "$truth" ] || extends "$tmp/truth.jsonl" "$tmp/board.jsonl"; then
			truth=$c
			mv "$tmp/board.jsonl" "$tmp/truth.jsonl"
		fi
	done <"$tmp/commits"
}

# judge: the board must continue the true one.
judge() {
	say "Comparing with the board in commit $truth."
	"$GLASSHOUSE_BIN" verify -extends "$tmp/truth.jsonl" ||
		fail "The board is damaged, or is not the board in commit $truth plus new messages. See the reason above. To repair it, run: git checkout $truth -- $BOARD. Then add what is missing as new messages and commit."
}

# swapped: the commit merges what is already pushed into another line of commits, and from now
# on that line would count as the branch. So it must continue every board on it.
swapped() {
	local c
	git rev-list --first-parent "$now" -- "$BOARD" >"$tmp/commits" || fail "The history cannot be read."
	while read -r c; do
		load "$c" || continue
		extends "$tmp/board.jsonl" "$tmp/now.jsonl" ||
			fail "This merge puts what is already pushed second, and commit $c on its own side holds a different board. Merge the other way round, which keeps all your work: git checkout $base, then git merge --no-ff $now, then git push origin HEAD:${BRANCH:-BRANCH}."
	done <"$tmp/commits"
}

# settled COMMIT: a human has compared the board in COMMIT, or a later version of it, and
# dismissed it. The file lies in .git, so every clone has to be told, and nobody can settle
# anything for others by pushing.
settled() {
	local s
	[ -f "$dismissed" ] || return 1
	while read -r s || [ -n "$s" ]; do # the last line may lack its end
		s=${s%$'\r'}
		is_sha "$s" || { [ -z "$s" ] || warn "A line in .git/glasshouse-settled is not a full commit number, so it counts for nothing: ${s:0:80}"; continue; }
		has_board "$s" && git show "$s:$BOARD" >"$tmp/settled.jsonl" && extends "$tmp/board.jsonl" "$tmp/settled.jsonl" && return
	done <"$dismissed"
	return 1
}
dismissed=$(git rev-parse --git-common-dir)/glasshouse-settled

# strangers looks at every other board in the history that this one does not continue.
strangers() {
	local c
	git rev-list --full-history "$now" -- "$BOARD" >"$tmp/commits" || fail "The history cannot be read."
	git rev-list --first-parent "$now" >"$tmp/line" || fail "The history cannot be read."
	while read -r c; do
		load "$c" || continue
		extends "$tmp/board.jsonl" "$tmp/now.jsonl" && continue
		settled "$c" && continue
		if ! grep -qx "$c" "$tmp/line" && [ "$(head -n 1 "$tmp/board.jsonl")" != "$(head -n 1 "$tmp/truth.jsonl")" ]; then
			fail "Commits $truth and $c hold two boards that do not even begin alike, and a merge joined them. No check can tell which is the true one, so a human should compare them. If this merge is not pushed yet and only brings in other work, undo it and use git merge --squash instead. If it is pushed, and the human finds that the board in $truth is the true one, the human can add the line $c to .git/glasshouse-settled."
		fi
		warn "Commit $c holds a different board. Either it was rewritten there and put right since, or a branch posted on a copy of its own. Have a human look at it."
	done <"$tmp/commits"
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
	git merge-base --is-ancestor "$base" "$now" || warn "This push replaced history (a force push). The board is still compared with the one it replaced, in commit $base."
elif [ -n "${DEFAULT_BRANCH:-}" ] && [ "${BRANCH:-}" != "$DEFAULT_BRANCH" ] && is_commit "refs/remotes/origin/$DEFAULT_BRANCH"; then
	say "This branch is new, so it is compared with the point where it left $DEFAULT_BRANCH."
	base=$(git merge-base "$now" "refs/remotes/origin/$DEFAULT_BRANCH") || {
		base=
		warn "This new branch shares no history with $DEFAULT_BRANCH."
	}
fi

if [ -n "$base" ]; then
	walk "$base"
	if [ -z "$truth" ]; then
		warn "No earlier board exists, so this one is accepted as new. Nothing outside it vouches for its contents."
	elif ! has_board "$base"; then
		warn "The board was missing just before this change. It is compared with the last true version instead."
	fi
	# A message added and taken back since then would block every later push, so follow
	# the new commits too.
	git rev-list --first-parent "$now" >"$tmp/line"
	if grep -qx "$(git rev-parse "$base^{commit}")" "$tmp/line"; then
		walk "$now" "^$base"
	elif [ -n "$truth" ] && git merge-base --is-ancestor "$base" "$now"; then
		swapped
	fi
else
	walk "$now"
	warn "There is no earlier push to compare with, so the board was only checked against this branch's own history, which its author could have rewritten."
fi
if [ -n "$truth" ]; then
	judge
	strangers
else
	"$GLASSHOUSE_BIN" verify || fail "The board is damaged. See the reason above."
fi
say "Board check passed."
