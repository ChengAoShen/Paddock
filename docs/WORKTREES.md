# Worktrees: how a conversation's folder lives and goes

Each conversation that edits a repository gets its own git worktree and its
own branch, in `<repo>/.paddock/worktrees/<session>`. Since 0.0.20 the branch
is named after the task: `paddock/<slug>-<short id>`, the slug made of the
ASCII words of the conversation's title (a teammate's is "<name>: <task>")
or else its first message, at most 40 characters, the short id the first 6
of the session id. A title with no ASCII word (Chinese) gives
`paddock/<short id>`. If that branch exists, the whole id is used.
Branches made before keep their `paddock/<session>` names; the folder name
stays the session id (`worktree.BranchFor`).
Read-only roles (advisor, research, plain chat) work in plan mode, but they get a worktree like every member: never the main checkout (`team_spawn.go`). Only a conversation with no repository gets none. The code is in
`internal/worktree` (git) and `internal/checkout/wtlife.go` (cleanup conditions, actions,
routes); `internal/checkout/housekeep.go` runs them. Their settings
(`ReclaimSettings`, `CleanupConditions`) and a member's worktree stay in
`internal/team`.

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
| 钉住 (pin) | — | — | — | never; no cleanup condition takes a pinned worktree |

Both archive and delete are refused while the agent is working or one of its
terminals is open. An idle agent is stopped first. Opening or resuming an
archived conversation makes the folder again from its branch
(`agentd.CheckSessionDir` → `worktree.Recreate`). If the branch is gone, the
folder is made from the latest checkpoint, or else from the project's branch.

Routes: `GET /v1/sessions/{id}/worktree`, `POST …/worktree/archive {confirm}`,
`POST …/worktree/delete {confirm}`, `PUT …/worktree/pin {pinned}`. A refusal
is 409, and its message says what would be lost.

## Cleanup conditions

Settings → Agents & teams → 工作目录. `ReclaimSettings.AutoClean` (on by
default) is the master switch, and each condition has its own switch
(`ReclaimSettings.Cleanup`, `PUT /v1/reclaim {"rules": {...}}`):

| Condition | Key | Default | Takes a worktree when |
|---|---|---|---|
| Teammate finished and merged | `member_merged` | **on** | a delegated teammate reported done and auto-merge merged its branch cleanly |
| Merged | `merged` | off | every commit of it is on a base (its parent's, its lead's, or the project's branch) |
| Unchanged for a day | `unchanged_1d` | off | its branch has no commit of its own and nothing is edited, for 24 h |
| Inactive for 30 days | `inactive_30d` | off | no activity for 30 days |

No condition takes a worktree within **1 hour** of its last activity. Activity
means the session's last change, the HEAD commit's time, or an auto-merge.
A worktree a condition takes goes together with its branch. A lead's worktree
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
Paddock works in, these are listed too, but only the opt-in conditions
(`merged`, `unchanged_1d`, `inactive_30d`) apply to them. The default condition
never does. They are never removed while git holds a lock on one or a
process works inside one (checked with `lsof`; if `lsof` cannot answer, that
counts as locked). All the blockers above apply to them too.

## Preview and history

- `GET /v1/housekeeping/worktrees/preview`: the master switch, the conditions (`"rules"`),
  and every worktree a condition (on or off) meets. `rule` is the first one
  that is on, and `Blockers` says what keeps it. Nothing is removed.
- `GET /v1/housekeeping/worktrees/history`: the last 50 runs (time, auto or
  manual, what was removed by which condition, what was blocked and why). A
  manual run ("Clean up now") is always recorded. A loop run is recorded
  when it removed something or when what it was blocked by changed.

The conditions are checked every 5 minutes, and with the daily housekeeping run. The
daily run also removes orphan folders in `.paddock/worktrees` (unknown to
git, older than a day) and old temporary files.

## A project's worktrees (the project menu › 工作目录…)

`GET /v1/projects/{id}/worktrees` lists every worktree of the project:
each conversation's (archived ones too) and Claude Code's own in
`.claude/worktrees`. Each row has its branch, conversation, state
(`running`, `asleep`, `archived`, `gone`; Claude Code's `idle` or `busy`),
ahead/behind its base (the lead's or parent's branch, else the default
branch), uncommitted files and last activity. The sheet's actions use the
routes above (open, archive, delete, pin; a Claude Code worktree is pinned
by path with `PUT /v1/housekeeping/worktrees/pin`).

`GET /v1/projects/{id}/setup` also returns `last`: the last run of the
setup command in a new worktree (command, start, how long, ok or the
error, the last 16 KB of output). It is kept in memory: a restarted Hub
has none until the next run.

## One task, several agents (versions)

A versions team gives one task to several agents. Each version works in
its own worktree on its own branch (named after it), all made from the
same snapshot of the lead. `GET /v1/teams/{id}/versions` compares each
version's branch with the lead's: commits ahead, files changed with
added/deleted lines, uncommitted files, its report. `POST
/v1/teams/{id}/versions/keep {session}` keeps one: what it left
uncommitted is committed on its own branch, its branch is merged into the
lead's (never into a protected branch; refused with 409 and nothing
changed while the lead or the version is at work, while the lead's
worktree is dirty or archived; refused with 409 on a conflict, the lead
untouched, the version's work then committed on its own branch), and the
other versions' folders are
archived. A version whose archive would lose work (uncommitted files) is
left as it is and named in `left`. The branches and conversations of all
versions stay.
