#!/usr/bin/env bash
# release.sh: the local steps of a Paddock release, in order, stopping at the
# first failure. See docs/RELEASING.md.
#
#   scripts/release.sh <version> --from <branch> --notes <notes-file>
#                      [--summary "<one line>"] [--dry-run] [--push]
#
# From the main checkout, on main, clean, equal to origin/main:
#   1. squash-merge <branch> into main (refusing files over 5 MB and build output);
#   2. set the version in app/mygo.json;
#   3. insert the notes' English part into site/docs-src/{en,zh}/changelog.md;
#   4. docgen, and a build of the website demo (site/demo, not committed);
#   5. go vet and go test -short for both modules;
#   6. commit it all as ONE commit "<version>: <summary>" on main.
# Then it prints the push, tag, release-notes and deploy commands for a
# person to run. --push runs the push and the tag itself, after you type the
# version to confirm. --dry-run checks and prints, and changes nothing.
set -euo pipefail

usage() { sed -n '5,6p' "$0" | sed 's/^# \{0,1\}//' >&2; exit 2; }

VERSION="" FROM="" NOTES="" SUMMARY="" DRY=0 PUSH=0
while [ $# -gt 0 ]; do
	case "$1" in
	--from) FROM=${2:-}; shift 2 ;;
	--from=*) FROM=${1#*=}; shift ;;
	--notes) NOTES=${2:-}; shift 2 ;;
	--notes=*) NOTES=${1#*=}; shift ;;
	--summary) SUMMARY=${2:-}; shift 2 ;;
	--summary=*) SUMMARY=${1#*=}; shift ;;
	--dry-run | -n) DRY=1; shift ;;
	--push) PUSH=1; shift ;;
	-h | --help) usage ;;
	-*) echo "release: unknown option $1" >&2; usage ;;
	*) [ -z "$VERSION" ] || usage; VERSION=$1; shift ;;
	esac
done
[ -n "$VERSION" ] && [ -n "$FROM" ] || usage
[ "$DRY" = 1 ] && [ "$PUSH" = 1 ] && { echo "release: --dry-run and --push do not go together" >&2; exit 2; }

export GOWORK=off GODEBUG=
MAX_BYTES=$((5 * 1024 * 1024))
TAG="v$VERSION"
ROOT=$(git rev-parse --show-toplevel)
cd "$ROOT"
[ -z "$NOTES" ] && NOTES="$ROOT/release/notes/notes-$VERSION.md"

say() { printf '\n== %s\n' "$*"; }
die() { printf 'release: %s\n' "$*" >&2; exit 1; }
# run: print a command; run it unless --dry-run.
run() {
	printf '+ %s\n' "$*"
	[ "$DRY" = 1 ] || "$@"
}

# ---------------------------------------------------------------- checks
say "Check the starting state"
echo "$VERSION" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$' || die "version $VERSION is not N.N.N"
[ -f "$NOTES" ] || die "no notes at $NOTES (give --notes <file>)"
[ "$(git branch --show-current)" = main ] || die "not on main (git switch main in the main checkout)"
[ -z "$(git status --porcelain)" ] || die "the tree is not clean: commit or remove the changes first"
git rev-parse -q --verify "$FROM^{commit}" >/dev/null || die "no branch $FROM"
git rev-parse -q --verify "refs/tags/$TAG" >/dev/null && die "tag $TAG exists already"
if [ "$DRY" = 1 ]; then
	echo "(dry run: not fetching; comparing with the local origin/main)"
else
	run git fetch -q origin main
fi
[ "$(git rev-parse main)" = "$(git rev-parse origin/main)" ] || die "main is not origin/main: pull or push first"
grep -q "^## $VERSION {#" site/docs-src/en/changelog.md && die "the changelog already has $VERSION"
START=$(git rev-parse HEAD)
AHEAD=$(git rev-list --count "main..$FROM")
[ "$AHEAD" -gt 0 ] || die "$FROM has nothing that main has not"
echo "main $(git rev-parse --short HEAD), $FROM $(git rev-parse --short "$FROM") ($AHEAD commits ahead), notes $NOTES"

# The squash's result, made without touching the tree (fails on a conflict).
MERGED=$(git merge-tree --write-tree --no-messages main "$FROM" 2>/dev/null | head -1) ||
	die "$FROM does not merge cleanly into main: merge main into it first"

# check_files <tree> <base>: refuse large files and build output that the
# commit would add or change.
check_files() {
	local tree=$1 base=$2 bad=0 path size
	while IFS= read -r path; do
		[ -n "$path" ] || continue
		case "$path" in
		app/app | app/app/* | site/demo/* | dist/* | */dist/* | *.app | *.app/* | paddock | *.test)
			echo "  build output: $path"; bad=1; continue ;;
		esac
		size=$(git cat-file -s "$tree:$path" 2>/dev/null || echo 0)
		if [ "$size" -gt "$MAX_BYTES" ]; then
			echo "  over 5 MB ($((size / 1048576)) MB): $path"; bad=1
		fi
	done <<EOF
$(git diff --name-only --no-renames --diff-filter=AMT "$base" "$tree")
EOF
	[ "$bad" = 0 ] || die "refusing to commit the files above (add them to .gitignore, or keep them out of git)"
}
check_files "$MERGED" main
echo "files: $(git diff --name-only main "$MERGED" | wc -l | tr -d ' ') changed, none over 5 MB, no build output"

# ---------------------------------------------------------------- notes
# The notes' English part: after "## English" when the notes have both
# languages, else the whole notes, up to a "---" line, without the title and
# the download line.
english() {
	awk '
		/^## English[[:space:]]*$/ { en = 1; out = ""; started = 0; next }
		/^## 中文/ { if (en) exit; skip = 1; next }
		/^---[[:space:]]*$/ { if (en || !skip) exit; next }
		/^# / { next }
		/^\*\*Download/ { next }
		skip && !en { next }
		{ sub(/[ \t]+$/, ""); if (!started && $0 == "") next; started = 1; out = out $0 "\n" }
		END { sub(/\n+$/, "\n", out); printf "%s", out }
	' "$1"
}
EN=$(english "$NOTES")
[ -n "$EN" ] || die "no English text found in $NOTES"
ID="v$(echo "$VERSION" | tr . -)"
DATE=$(date +%F)
# The changelog section: notes headings (## or ###) become ### with ids.
SECTION=$(
	printf '## %s {#%s}\n\n*%s*\n\n' "$VERSION" "$ID" "$DATE"
	printf '%s\n' "$EN" | awk -v id="$ID" '
		/^###? / {
			h = $0; sub(/^###? /, "", h)
			s = tolower(h); gsub(/[^a-z0-9]+/, "-", s); gsub(/^-+|-+$/, "", s)
			if (s == "") s = "section"
			if (used[s]++) s = s "-" used[s]
			printf "### %s {#%s-%s}\n", h, id, s; next
		}
		{ print }'
)
HEADS=$(printf '%s\n' "$EN" | sed -n 's/^###* //p')
if [ -z "$SUMMARY" ]; then
	SUMMARY=$(printf '%s\n' "$HEADS" | grep -v -i '^upgrade notes$' | head -4 | paste -sd ';' - | sed 's/;/; /g')
	[ -n "$SUMMARY" ] || SUMMARY="release"
fi
MSG=$(
	printf '%s: %s\n\n' "$VERSION" "$SUMMARY"
	printf 'Squash of %s (%s, %s commits).\n\nHighlights:\n' "$FROM" "$(git rev-parse "$FROM")" "$AHEAD"
	printf '%s\n' "$HEADS" | grep -v -i '^upgrade notes$' | sed 's/^/- /'
)

# ---------------------------------------------------------------- steps
# From here on a failure leaves main half done: say how to start over.
on_exit() { [ $? = 0 ] || echo "release: stopped. main is left as it is; to start over: git reset --hard $START" >&2; }
[ "$DRY" = 1 ] || trap on_exit EXIT

say "1. Squash-merge $FROM into main"
run git merge -q --squash --no-commit "$FROM"

say "2. Version $VERSION in app/mygo.json"
echo "+ app/mygo.json: \"version\": \"$(sed -n 's/^  "version": "\(.*\)",$/\1/p' app/mygo.json)\" -> \"$VERSION\""
if [ "$DRY" = 0 ]; then
	sed -i.bak "s/^  \"version\": \"[^\"]*\",\$/  \"version\": \"$VERSION\",/" app/mygo.json && rm app/mygo.json.bak
	grep -q "^  \"version\": \"$VERSION\",\$" app/mygo.json || die "could not set the version in app/mygo.json"
fi
EXT=internal/browser/ext/manifest.json
if [ -f "$EXT" ] && ! git show "$MERGED:$EXT" | grep -q "\"version\": \"$VERSION\""; then
	echo "note: $EXT is not $VERSION (the extension keeps its own version; change it on the branch if it should move)"
fi

say "3. Changelog section in site/docs-src/{en,zh}/changelog.md"
printf '%s\n' "$SECTION" | sed 's/^/  | /' | head -12
echo "  | … ($(printf '%s\n' "$SECTION" | wc -l | tr -d ' ') lines)"
if [ "$DRY" = 0 ]; then
	SEC_FILE=$(mktemp)
	printf '%s\n\n' "$SECTION" >"$SEC_FILE"
	for l in en zh; do
		f=site/docs-src/$l/changelog.md
		awk -v sec="$SEC_FILE" '
			!done && /^## / { while ((getline line < sec) > 0) print line; done = 1 }
			{ print }
			END { if (!done) { while ((getline line < sec) > 0) print line } }
		' "$f" >"$f.new" && mv "$f.new" "$f"
		grep -q "^## $VERSION {#$ID}" "$f" || die "could not insert the section into $f"
	done
	rm -f "$SEC_FILE"
fi

say "4. Docs (docgen) and the website demo"
run go run ./site/tools/docgen
STAMP=$(mktemp)
sleep 1 # so the demo's files are newer than the stamp
if [ "$DRY" = 1 ]; then
	echo "+ sh app/cmd/paddock-web/build.sh   (then: site/demo/index.html is new and names parts that exist)"
else
	echo "+ sh app/cmd/paddock-web/build.sh"
	ok=1
	sh app/cmd/paddock-web/build.sh || ok=0
	if [ "$ok" = 1 ]; then
		# build.sh used to hide its errors; trust only a fresh index.html
		# whose WebAssembly parts are all there.
		[ site/demo/index.html -nt "$STAMP" ] || ok=0
		parts=$(grep -o 'paddock-web\.[0-9a-f]*\.[0-9]*\.wasm' site/demo/index.html | sort -u || true)
		[ -n "$parts" ] || ok=0
		for p in $parts; do [ -s "site/demo/$p" ] || ok=0; done
	fi
	if [ "$ok" = 0 ]; then
		echo "release: the web demo did not build. The compiler says:" >&2
		T=$(mktemp -d)
		(cd app && go tool mygo build -platform web -o "$T" ./cmd/paddock-web) >&2 || true
		rm -rf "$T" "$STAMP"
		false
	fi
fi
rm -f "$STAMP"

say "5. Vet and short tests (both modules)"
# Only the packages git tracks: the main checkout also holds material that
# is not in git (marketing/, stores/, release/), some of it Go.
tracked_pkgs() { # $1: module dir, "." or "app"
	git ls-files -- "$1" | grep '\.go$' | grep -v '/testdata/' |
		{ if [ "$1" = . ]; then grep -v '^app/'; else sed 's|^app/||'; fi; } |
		xargs -n1 dirname | sort -u | sed 's|^|./|; s|^\./\.$|.|'
}
ROOTPKGS=$(tracked_pkgs .)
APPPKGS=$(tracked_pkgs app)
run go vet $ROOTPKGS
run go test -short $ROOTPKGS
run sh -c "cd app && go vet $(echo $APPPKGS) && go test -short $(echo $APPPKGS)"
# Every desktop platform the release builds must compile (0.0.22's first
# release run failed on Windows only: a file behind a build tag).
# go build refuses a folder with only tests in it, so only the packages
# with code for that platform are built.
built() { # $1 GOOS/GOARCH, then packages
	t=$1; shift
	GOOS=${t%/*} GOARCH=${t#*/} go list -e -f '{{if .GoFiles}}{{.ImportPath}}{{end}}' "$@"
}
for t in windows/amd64 linux/amd64; do
	run sh -c "GOOS=${t%/*} GOARCH=${t#*/} go build $(echo $(built $t $ROOTPKGS))"
	run sh -c "cd app && GOOS=${t%/*} GOARCH=${t#*/} go build $(echo $(cd app && built $t $APPPKGS))"
done

say "6. One commit on main"
run git add -A -- app/mygo.json site/docs-src/en/changelog.md site/docs-src/zh/changelog.md site/docs site/zh/docs
if [ "$DRY" = 1 ]; then
	echo "+ git commit -F - <<EOF"
	printf '%s\n' "$MSG" | sed 's/^/  | /'
	echo "  EOF"
else
	[ -z "$(git status --porcelain | grep -v '^[MADRT] ' || true)" ] ||
		{ git status --short | grep -v '^[MADRT] ' >&2; die "files changed outside the release paths (above)"; }
	check_files "$(git write-tree)" "$START"
	printf '%s\n' "$MSG" | git commit -q -F -
	trap - EXIT
	git log --stat --oneline -1 | tail -3
fi

# ---------------------------------------------------------------- the rest
NOTES_ABS=$(cd "$(dirname "$NOTES")" && pwd)/$(basename "$NOTES")
REST=$(
	cat <<EOF
git push origin main
git tag $TAG && git push origin $TAG
#   release.yml waits for CI on the commit, then builds (about 8-12 min):
gh run watch \$(gh run list -w release.yml -L 1 --json databaseId -q '.[0].databaseId')
gh release edit $TAG --notes-file $NOTES_ABS
curl -s https://dl.paddock.ing/latest.json    # the mirror has $VERSION within 5 minutes
#   the website: wrangler uploads site/ from the working tree, so build the demo first (it is not in git):
sh app/cmd/paddock-web/build.sh && CLOUDFLARE_ACCOUNT_ID=\${CLOUDFLARE_ACCOUNT_ID:?see release/HANDOFF.md} npx wrangler deploy -c deploy/site/wrangler.jsonc
scripts/cleanup-branches.sh            # then --yes, to delete $FROM and its worktree
EOF
)

if [ "$PUSH" = 1 ]; then
	say "Push and tag"
	printf 'This pushes main and the tag %s to origin, which starts the release.\nType the version to confirm: ' "$TAG"
	read -r answer </dev/tty
	[ "$answer" = "$VERSION" ] || die "not confirmed; nothing pushed"
	git push origin main
	git tag "$TAG"
	git push origin "$TAG"
	REST=$(printf '%s\n' "$REST" | sed '1,2d')
fi

say "Done$([ "$DRY" = 1 ] && echo ' (dry run: nothing was changed)'). Now, by hand:"
printf '%s\n' "$REST" | sed 's/^/  /'
echo
echo "  iOS stays by hand, only when the owner says: see docs/RELEASING.md (iOS) and"
echo "  release/HANDOFF.md, \"App Store Connect helpers\"."
