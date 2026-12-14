# Branch review for 0.0.21 (plan item 5)

Read-only. Nothing was merged, and no branch was changed or deleted.
Compared against `paddock/paddock-053d0b` at 6fa9bc92, with `git cherry -v` and the diffs of every commit it marks `+`.

`git cherry` marks a commit `+` when its patch is not upstream byte for byte. Several of these are already in under another id, with later edits on top. Each is checked by looking for its code in main.

## Verdicts

| Branch | Verdict |
|---|---|
| `paddock/c3751c83d879` | Already in. |
| `site/demo-graph` | Already in (code). The demo commit is obsolete. |
| `backup/pre-rewrite-0.0.9` | Already in. Only the masking test's rewritten key line differs; keep the backup branch only if you want the history. |
| `paddock/3b21d8588329` | Already in. |
| `paddock/68f83bdbfa42` | Already in. Nothing is left over (cherry shows no `+`). |
| `paddock/683612ca7ce4` | Worth a look: two icon tests. Test only, no conflict. |
| `paddock/bb0e7fadd3db` | Obsolete. Main does "one-shot" members another way. |
| `paddock/c0c8ffb66cfc` | Already in. |

## Details

### paddock/c3751c83d879 (2 commits ahead of main)
- `9cba5bd9` "Show encrypted event details in mobile push notifications" is `+`. Main has the same change as `0871565b`, with the same files. `app/mobilepush/push.go` is identical. The two files that differ (`app/client/notify.go`, `internal/hubserve/hubserve.go`) are main being ahead: it uses `Preview(m.Text)` and serves the relay it left.
- `6e0d1b24` is already upstream.
- Decision: nothing to bring in.

### site/demo-graph (3 commits)
- `596df16c` graph keeps the first lively team open, and a narrow Graph shows a small card beside the clicked agent. The code is in main: `lively()` in `graph/layout.go`, `popCard()` in `panel.go`, and the tests `TestLayoutKeepsFirstTeamOpen`, `TestGraphNarrowPopCard` and `TestPopPlace`. A merge would conflict only because main moved on.
- `a81af820` is a rebuilt demo (the `.wasm` parts and `index.html`). It is obsolete: the demo is rebuilt at each release, and 0.0.21 changes the layout anyway.
- `d969bdc5` is already upstream.
- Decision: nothing to bring in.

### backup/pre-rewrite-0.0.9 (54 commits ahead, history from before the 0.0.9 rewrite)
- Only `04b5eaaa` "masking secrets is real and on by default" is `+`. Main has it as `4d097e27` with the same message, and the later `eb29dcac` (masking off by default, a request masking cannot read is held back with a 503). The diff between `04b5eaaa` and `4d097e27` is one line in `internal/masking/patterns_test.go`: main builds the fake Stripe key from two parts (`"sk_" + "live_…"`). That is the line that tripped GitHub push protection and caused the rewrite.
- The other 53 commits are upstream.
- Decision: nothing to bring in. Do not merge this branch: its history holds the unsplit fake key.

### paddock/3b21d8588329 (5 commits)
- `2dee7912` "Preserve person prompts and paused queue behavior" is `+`. Main has the same behaviour: the `OriginAdvisor`, `OriginReview`, `OriginSecretary` and `OriginTask` constants in `internal/agentd/queue.go`, and the `[Paddock review]` queue filter in `app/client/fold.go`. `promptSource` is now exported there as `PromptSource`.
- The other four are upstream.
- Decision: nothing to bring in. A merge conflicts in `fold.go` and `queue.go` because of the later edits.

### paddock/68f83bdbfa42 (33 commits)
- `git cherry` shows no `+`: all 33 are upstream.
- Decision: nothing to bring in.

### paddock/683612ca7ce4 (1 commit, a "leftovers" save)
- `869a072f` adds `app/nui/icons_export_test.go` (13 lines) and `app/nui/icons_used_test.go` (402 lines). Together they check that every icon name in the table has its symbol, and that every icon name used in code is in the table. Main has neither file.
- Conflict risk: none (`git merge-tree` is clean; the files are new).
- Worth bringing in, but as a test. I did not run it on main, so it may flag icons missing today. If it does, fix those icons or the names, or skip the commit.

### paddock/bb0e7fadd3db (1 commit)
- `137caad2` adds a `OneShot` field to `store.Session` (a member started for one task, closed once it reports done, resumed by a new task), with a `one_shot` column and the insert changes in `internal/store`.
- Main has a different design for the same idea, in `internal/store/drafts.go` (a lifetime of "keep", "idle", or closed after the report), with `TestOneShotMemberClosesAndAcceptsAnotherTask` in `internal/team/reclaim_test.go`. The branch's field is not used by main.
- Conflict risk: high (it touches the session schema and the insert statements, and conflicts now).
- Decision: obsolete. Do not merge.

### paddock/c0c8ffb66cfc (1 commit)
- `83549620` stops recording a session's whole diff as a deliverable: it removes `diffDeliverable` from `internal/team/ingest.go` and hides old `diff://` rows in `ListDeliverables`. Main has this: no `diffDeliverable`, and `ListDeliverables` excludes `diff://` rows (with `GLOB`) plus a store test.
- Decision: nothing to bring in. A merge would conflict in six files.

## Suggested cleanup (the owner decides)
- Safe to delete: `c3751c83d879`, `site/demo-graph`, `3b21d8588329`, `68f83bdbfa42`, `bb0e7fadd3db`, `c0c8ffb66cfc`, and `backup/pre-rewrite-0.0.9` (once the owner no longer wants the old history).
- Keep until decided: `683612ca7ce4`, if the icon tests are wanted. After that it can go too.
- Record the commit ids before deleting.
