#!/usr/bin/env bash
# cleanup-branches.sh: list the paddock/* branches whose work is all in main
# (merged, or squash-merged by scripts/release.sh), with their worktrees.
# With --yes, remove those worktrees and delete those branches.
#
#   scripts/cleanup-branches.sh [--yes] [--base <branch>] [<glob> ...]
#
# The glob defaults to paddock/*; the base to main. A branch counts as merged
# when it is in the base, in a branch scripts/release.sh squashed into it, or
# when merging it into the base would change nothing. Never touched: main,
# the base, the branch checked out here, unmerged branches, and a worktree
# with uncommitted changes (git worktree remove refuses it; no --force).
set -euo pipefail

YES=0 BASE=main
GLOBS=()
while [ $# -gt 0 ]; do
	case "$1" in
	--yes | -y) YES=1; shift ;;
	--base) BASE=${2:?}; shift 2 ;;
	-h | --help) sed -n '2,11p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
	-*) echo "cleanup-branches: unknown option $1" >&2; exit 2 ;;
	*) GLOBS+=("$1"); shift ;;
	esac
done
[ ${#GLOBS[@]} -gt 0 ] || GLOBS=("paddock/*")

cd "$(git rev-parse --show-toplevel)"
HERE=$(git branch --show-current || true)
BASE_TREE=$(git rev-parse "$BASE^{tree}")

# The branch tips that scripts/release.sh squashed into the base: its
# commits say "Squash of <branch> (<full sha>, …)". A branch whose tip is in
# one of those is merged, even though the release commit added more.
SQUASHED=$(git log -n 200 --format=%B "$BASE" | sed -n 's/^Squash of [^ ]* (\([0-9a-f]\{40\}\),.*/\1/p')

# in_squash <branch>: its tip is in a squashed tip.
in_squash() {
	local s
	for s in $SQUASHED; do
		git cat-file -e "$s^{commit}" 2>/dev/null && git merge-base --is-ancestor "$1" "$s" && return 0
	done
	return 1
}

# worktree_of <branch>: the path of the worktree that has it checked out.
worktree_of() {
	git worktree list --porcelain | awk -v b="refs/heads/$1" '
		/^worktree / { p = substr($0, 10) }
		$0 == "branch " b { print p; exit }'
}

merged=() unmerged=0
for ref in $(git for-each-ref --format='%(refname:short)' "${GLOBS[@]/#/refs/heads/}"); do
	case "$ref" in main | "$BASE" | "$HERE") continue ;; esac
	if git merge-base --is-ancestor "$ref" "$BASE"; then
		merged+=("$ref")
	elif in_squash "$ref"; then
		merged+=("$ref") # squashed by scripts/release.sh
	elif tree=$(git merge-tree --write-tree --no-messages "$BASE" "$ref" 2>/dev/null | head -1) && [ "$tree" = "$BASE_TREE" ]; then
		merged+=("$ref") # squash-merged: its changes are all in the base already
	else
		unmerged=$((unmerged + 1))
	fi
done

if [ ${#merged[@]} -eq 0 ]; then
	echo "Nothing merged into $BASE to clean up ($unmerged unmerged branch(es) kept)."
	exit 0
fi
echo "Merged into $BASE ($unmerged unmerged branch(es) kept):"
for b in "${merged[@]}"; do
	wt=$(worktree_of "$b")
	echo "  $b${wt:+   worktree $wt}"
done
if [ "$YES" = 0 ]; then
	echo "Run again with --yes to delete them."
	exit 0
fi

fail=0
for b in "${merged[@]}"; do
	wt=$(worktree_of "$b")
	if [ -n "$wt" ]; then
		if ! git worktree remove "$wt"; then
			echo "  kept $b: its worktree $wt has changes" >&2
			fail=1
			continue
		fi
	fi
	git branch -D "$b" >/dev/null && echo "  deleted $b${wt:+ and $wt}"
done
git worktree prune
exit $fail
