# Releasing and the git workflow

## How to release

Write the notes first: `release/notes/notes-<v>.md` in the main checkout (outside git), Chinese then English, as before. Then, in the main checkout, on a clean `main` equal to `origin/main`:

```sh
scripts/release.sh 0.0.22 --from paddock/<lead-branch> \
    --notes release/notes/notes-0.0.22.md --dry-run     # look first; changes nothing
scripts/release.sh 0.0.22 --from paddock/<lead-branch> \
    --notes release/notes/notes-0.0.22.md [--summary "one line"]
```

The script works on the checkout it is run from. If `main` does not have the script yet (0.0.22, the release that brings it), run it by path from the lead's worktree: `bash .paddock/worktrees/<lead>/scripts/release.sh …`.

It stops at the first failure and says how to start over (`git reset --hard <start>`). In order:

1. Checks: clean tree, on `main`, `main` = `origin/main` (after a fetch), the tag is new, the branch merges cleanly.
2. Squash-merges the branch. It refuses files over 5 MB and build output (`app/app`, `dist/`, `*.app`, `site/demo/`).
3. Sets `"version"` in `app/mygo.json`.
4. Puts the notes' English part at the top of `site/docs-src/{en,zh}/changelog.md` (English in both), with today's date and `{#v0-0-22-…}` ids.
5. `go run ./site/tools/docgen`, then `sh app/cmd/paddock-web/build.sh`. A demo build that fails, or that leaves `site/demo` unchanged, stops the release and prints the compiler's errors. The demo is only checked here. It is not committed: `site/demo/` is in `.gitignore`.
6. `go vet` and `go test -short` for the root module and `app/`, with `GOWORK=off`.
7. One commit on `main`: `<v>: <summary>`, with the notes' section headings as the highlights in its body. The summary defaults to the first four headings.

It then prints the rest, for a person to run:

```sh
git push origin main
git tag v<v> && git push origin v<v>          # release.yml: waits for CI, builds, publishes (8-12 min)
gh release edit v<v> --notes-file release/notes/notes-<v>.md
curl -s https://dl.paddock.ing/latest.json    # the mirror picks up the new version within 5 minutes
sh app/cmd/paddock-web/build.sh &&           # the website: build the demo first (not in git), then
  CLOUDFLARE_ACCOUNT_ID=… npx wrangler deploy -c deploy/site/wrangler.jsonc   # upload site/ (the id is in release/HANDOFF.md)
scripts/cleanup-branches.sh --yes             # delete the released branch and its worktree
```

`--push` runs the first two lines itself after you type the version to confirm. Ask the owner before pushing.

Still manual:

- **iOS**, only when the owner says so: `gh workflow run ios.yml -f tag=v<v>`, then the App Store Connect helpers in `release/HANDOFF.md`.
- **The download mirror** (`deploy/dl`) is redeployed only when its code changes: `node --test deploy/dl/test/`, then `npx wrangler deploy -c deploy/dl/wrangler.jsonc`.
- **The browser extension** has its own version in `internal/browser/ext/manifest.json`. The script warns when it differs from the release; change it on the branch if needed.

## The git workflow

- **Branches are short-lived.** Make one branch (and worktree) per piece of work, merge it into the lead branch, and delete it as soon as it is merged.
- **`main` gets one squashed commit per release**, made by `scripts/release.sh`. Nothing else is committed to `main` directly.
- **Nothing big and nothing built goes into git.** Keep files to 1 MB or less. CI fails on any file over 5 MB, and on build output (`scripts/check-large-files.sh`). Build output belongs in `.gitignore`: `app/app`, `dist/`, `*.app`, binaries, `*.test`, and the website demo `site/demo/`, which is built right before a site deploy. To check before every commit, in every worktree of a clone, run `git config core.hooksPath scripts/hooks`.
- **Commit explicit paths** (`git add <paths>`), never `git add -A` on the whole tree, never `git stash`. Many agents share one checkout.
- **Clean up right after merging.** Remove the branch and its worktree:

```sh
scripts/cleanup-branches.sh                 # list paddock/* branches whose work is all in main, with their worktrees
scripts/cleanup-branches.sh --yes           # remove those worktrees and delete those branches
scripts/cleanup-branches.sh --base paddock/<lead>   # the same against the lead branch, during a release cycle
```

A branch counts as merged when it is in the base, inside a branch tip that `release.sh` squashed (its commit records the full SHA), or when merging it into the base would change nothing. The script never touches `main`, the base, the branch checked out where it runs, an unmerged branch, or a worktree with uncommitted changes.
