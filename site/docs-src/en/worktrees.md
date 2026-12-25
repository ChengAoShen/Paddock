# Worktrees

Each conversation that edits a git repository works in its own **worktree**, on its own branch, so Agents never step on each other's files. The folder is `<repo>/.paddock/worktrees/<conversation>`. Read-only Agents (advisors, research, plain chat) get none.

## Branch names {#branches}

A branch is named after the task: `paddock/<words>-<short id>`. The words are the ASCII words of the conversation's title (a teammate's is "name: task"), or else of its first message, at most 40 characters; the short id is the first 6 characters of the conversation's id. A title with no ASCII word (Chinese, say) gives `paddock/<short id>`. Branches made before 0.0.20 keep their names.

In a versions team, each version's branch is named after it.

## New worktrees {#create}

- **`.worktreeinclude`**: a file at the repository's root, in gitignore syntax. The files it names that git ignores (such as `.env`) are copied from the main checkout into each new worktree. Tracked files come with the branch anyway.
- **Setup command**: a project can have a command (such as `npm install`) that runs once in each of its new worktrees, in the background, after the copies, for at most 10 minutes. Its output goes to the Hub's log; a failure is only logged. Set it in the project's **Worktrees…** sheet.

## Archive, delete, pin {#actions}

In a conversation's **⋯ › More**, and in the project's worktrees sheet:

| Action | Folder | Branch | Conversation |
|---|---|---|---|
| Archive worktree | removed | kept | kept |
| Delete worktree | removed | removed | kept |
| Pin worktree | kept | kept | kept; no cleanup condition takes it |

Opening or resuming a conversation whose worktree was archived makes the folder again from its branch. Neither is done while the Agent works or one of its terminals is open; an idle Agent is stopped first. When something would be lost (uncommitted files, git-ignored files only it has, and for Delete also commits on no other branch), Paddock says what and asks first.

## Cleanup conditions {#rules}

**Settings › Agents & teams › Worktree folders**. **Clean up worktree folders automatically** is the master switch (on), and each condition has its own:

| Condition | Default | Takes a worktree when |
|---|---|---|
| A teammate finished and its branch merged cleanly | **on** | a teammate reported done and its branch merged into its lead's |
| All its commits are merged | off | every commit of it is on a base branch |
| Unchanged for a day | off | its branch has no commit of its own and nothing is edited, for 24 hours |
| Inactive for 30 days | off | nothing happened in it for 30 days |

No condition takes a worktree within an hour of its last activity. A worktree a condition takes goes with its branch; a lead's waits until its team's other worktrees are gone. The conditions are checked every 5 minutes.

A worktree is **never** removed while: its Agent runs, a terminal of it is open, it has uncommitted files or commits on no base, it has git-ignored files only it has (such as `.env`; copies from `.worktreeinclude` and build output do not count), another conversation works in it, a deliverable in it changed since Paddock saved it, it is pinned or locked, or git cannot tell its state.

![Settings › Storage & diagnostics: the cleanup conditions, the preview and the history](/img/docs/worktrees-en.jpg)

- **Preview** lists what the conditions would remove now (and by which one) and what they keep (and why).
- **History** lists the last runs: how many removed and kept, and which.
- **Clean up now** (in **Settings › Storage & diagnostics**) checks the conditions at once.

## A project's worktrees {#project}

A project's menu in the sidebar (its **⋯**, or a right click) › **Worktrees…** opens a sheet:

![A project's worktrees: the setup command, then every worktree with its state and branch](/img/docs/projectwt-en.jpg)

- At the top, the **Setup command**, with **Save**, and its last run: succeeded or failed, how long, when, and the last lines of its output.
- Under it, **All worktrees**: each conversation's (archived ones too) and Claude Code's own. Each row has its name, its state (running, asleep, archived, idle), its branch, how far it is ahead and behind its base, uncommitted files and when it last changed. Its buttons: open the conversation, archive, delete, pin.

## Claude Code's own worktrees {#claude-code}

Claude Code makes worktrees for its own sub-agents in `<repo>/.claude/worktrees/`, on `worktree-*` branches. For the repositories Paddock works in, they are listed too (their button shows the folder in Finder), and they can be pinned. Only the conditions that are off by default ever apply to them, and never while git holds a lock on one or a process works inside one.

## Best of versions {#versions}

A versions team gives one task to several Agents, each in its own worktree, all made from the same snapshot. **Compare versions…** shows them side by side; **Keep this one** merges that version into the lead's branch and archives the other versions' folders. Their branches and conversations stay. See [Teams](teams#versions).
