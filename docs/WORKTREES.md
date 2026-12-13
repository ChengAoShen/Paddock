# Worktrees: how a conversation's folder lives and goes

Each conversation that edits a repository gets its own git worktree and its
own branch (`paddock/<session>`, in `<repo>/.paddock/worktrees/<session>`).
Read-only roles (advisor, research, plain chat) get none. The code is in
`internal/worktree` (git) and `internal/team/wtlife.go` (rules, actions,
routes); `internal/team/housekeep.go` runs them.

## Creation

- `worktree.Create` adds the worktree, then copies the files of the main
  checkout that **`.worktreeinclude`** names (gitignore syntax) and that git
  ignores, such as `.env`. Tracked files come with the branch anyway. A
  file the worktree already has stays.
- A project may have a **setup command** (`GET|PUT /v1/projects/{id}/setup`,
  `{command}`). agentd runs it once in each new worktree of the project,
  in the background, via `sh -c` (or `cmd /C`) for at most 10 minutes. Its
  output and exit status go to the Hub's log. A failure is only logged.
- A worktree that is made again (see Archive) gets the `.worktreeinclude`
  copies again.

## The person's actions (conversation ⋯ › More)

| Action | Folder | Branch | Conversation | Refused without `confirm` when |
|---|---|---|---|---|
| 归档工作目录 (archive) | removed | kept | kept | uncommitted files, git-ignored files only it has |
| 删除工作目录 (delete) | removed | removed | kept | the above, or commits on no base |
| 钉住 (pin) | — | — | — | never; no auto-clean rule takes a pinned worktree |

Both archive and delete are refused while the agent is working or one of its
terminals is open. An idle agent is stopped first. Opening or resuming an
archived conversation makes the folder again from its branch
(`agentd.CheckSessionDir` → `worktree.Recreate`). If the branch is gone, the
folder is made from the latest checkpoint, or else from the project's branch.

Routes: `GET /v1/sessions/{id}/worktree`, `POST …/worktree/archive {confirm}`,
`POST …/worktree/delete {confirm}`, `PUT …/worktree/pin {pinned}`. A refusal
is 409, and its message says what would be lost.

## Auto-clean rules

Settings → Agents & teams → 工作目录. `ReclaimSettings.AutoClean` (on by
default) is the master switch, and each rule has its own switch
(`ReclaimSettings.Rules`, `PUT /v1/reclaim {"rules": {...}}`):

| Rule | Key | Default | Takes a worktree when |
|---|---|---|---|
| Teammate finished and merged | `member_merged` | **on** | a delegated teammate reported done and auto-merge merged its branch cleanly |
| Merged | `merged` | off | every commit of it is on a base (its parent's, its lead's, or the project's branch) |
| Unchanged for a day | `unchanged_1d` | off | its branch has no commit of its own and nothing is edited, for 24 h |
| Inactive for 30 days | `inactive_30d` | off | no activity for 30 days |

No rule takes a worktree within **1 hour** of its last activity. Activity
means the session's last change, the HEAD commit's time, or an auto-merge.
A worktree a rule takes goes together with its branch. A lead's worktree
waits until none of its team's other worktrees is left.

The old timers (a never-committed branch removed after 1 hour, and the soft
cap of 12 sleeping worktrees per repository) are gone. Many sleeping
worktrees (more than 12) are only logged as a warning.

## Blockers

If any of these holds, the worktree is never removed, and the code is
recorded in the preview and the history:

| Code | Meaning |
|---|---|
| `agent_running` | its agent process is up (starting, running, waiting, idle) |
| `terminal_open` | a terminal of its session still runs |
| `uncommitted` | uncommitted or untracked files |
| `unmerged` | commits on no base |
| `ignored_files` | git-ignored files only it has (listed). Left out: copies `.worktreeinclude` made, `.paddock/`, `.claude/worktrees/`, and what a build makes again (`node_modules`, `dist`, `*.log`, …) |
| `in_use` | another session works in it or inside it |
| `unsaved_deliverables` | a deliverable in it changed since Paddock saved it |
| `pinned` | the person pinned it |
| `locked` | `git worktree lock`, or (Claude Code's) a process with its working folder inside |
| `team_worktrees` | a lead whose team still has other worktrees |
| `unknown_state` | git could not tell |

## Claude Code's own worktrees

Claude Code makes worktrees for its own sub-agents in
`<repo>/.claude/worktrees/*`, on `worktree-*` branches. For the repositories
Paddock works in, these are listed too, but only the opt-in rules
(`merged`, `unchanged_1d`, `inactive_30d`) apply to them. The default rule
never does. They are never removed while git holds a lock on one or a
process works inside one (checked with `lsof`; if `lsof` cannot answer, that
counts as locked). All the blockers above apply to them too.

## Preview and history

- `GET /v1/housekeeping/worktrees/preview`: the master switch, the rules,
  and every worktree a rule (on or off) meets. `Rule` is the first rule
  that is on, and `Blockers` says what keeps it. Nothing is removed.
- `GET /v1/housekeeping/worktrees/history`: the last 50 runs (time, auto or
  manual, what was removed by which rule, what was blocked and why). A
  manual run ("Clean up now") is always recorded. A loop run is recorded
  when it removed something or when what it was blocked by changed.

The rules run every 5 minutes, and with the daily housekeeping run. The
daily run also removes orphan folders in `.paddock/worktrees` (unknown to
git, older than a day) and old temporary files.

## Settings (for SPEC-界面.md §8)

工作目录 card, in Agents & teams, under the idle stop:

- 自动清理工作目录: the master switch.
- One switch per rule, in the order above. A rule's explanation shows on
  hover, not as small print.
- 预览: each worktree that would go (with its rule), and each that is kept
  (with its blockers in words).
- 执行记录: the last 10 runs ("删除 N 个，保留 M 个", the names removed,
  and how long ago).

The old switch "休眠满 7 天后删除已合并的工作树" is gone.
