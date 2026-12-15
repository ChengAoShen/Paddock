# Where data lives

Everything Paddock keeps is on your own machines, most of it on the Hub, in one folder.

## Paddock's data folder {#folder}

On macOS and Linux, `~/.paddock` in your home folder. Paddock 0.0.7 and earlier kept it in `~/.config/paddock`: the first start of 0.0.8 moves it once and leaves a link at the old place. On Windows it is still `%USERPROFILE%\.config\paddock`. To use another folder, set `PADDOCK_HOME` before starting Paddock.

| In it | What it is |
|---|---|
| `gateway.json` | The pool's settings: the vendors and API keys you added, groups, account order |
| `state.json` | The pool's state: usage windows, resting accounts |
| `accounts/` | The sign-ins you made through Paddock, one folder each |
| `paddock.db` | Projects, teams and their messages, approvals and approval rules, deliverables |
| `sessions/` | Each conversation's events |
| `attachments/` | Files sent into conversations |
| `workflows.db` | Rules and their runs |
| `secretary/` | The Secretary Bot's folder, with its long-term notes |
| `browser/` | The Agents' own browser: its profile, with the sites you signed in to there |
| `library/` | The library's instructions, skills and MCP servers |
| `backups/library/` | The program files as they were before each library sync (last 20) |
| `agents/<program>/backup/` | A program's own files as they were before Paddock set it up for the pool |
| `routes/` | The routing log, one file a day, kept 7 days |
| `logs/` | Paddock's log, kept 7 days and at most 20 MB |
| `hub.json`, `devices.json`, `remote.json` | The Hub's keys, the paired devices, the relay setting |

The desktop app's own settings (appearance, language, notifications, which Hub it follows) are in the system's folder for app data.

## In your projects {#projects}

Each Agent of a team works in its own git worktree under `.paddock/worktrees/` in the repository, and files you attach are copied to `.paddock/attachments/` there. Which worktrees Paddock removes by itself, and what it never removes: see [Worktrees](worktrees#rules).

## The agent programs' own folders {#programs}

Claude Code, Codex and the others keep their own data where they always do (`~/.claude`, `~/.codex`…). Paddock changes their files only when you set a program up for the pool or sync the library, and keeps a copy first (see the table). **Revert** on **Agent programs**, or `paddock agents restore AGENT`, puts a program's settings back.

## Back up {#backup}

Quit Paddock (<kbd>⌘Q</kbd>) and copy the data folder. It holds API keys and sign-ins: keep the copy private.

## Remove everything {#remove}

1. On **Agent programs**, **Revert** each program you set up (or `paddock agents restore AGENT`).
2. Archive or delete the worktrees you no longer need, from a project's **Worktrees…** sheet (see [Worktrees](worktrees#project)).
3. Quit Paddock and delete the data folder and the app.
