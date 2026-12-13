# First five minutes

From a fresh install to one Agent at work, with you approving its first change. You need at least one agent program on the machine (Claude Code, Codex or another): Paddock can install the common ones.

## 1. Open Paddock {#open}

1. The first screen says what Paddock is. Click **Continue**.
2. Under **Where do your agents run?** choose **Use this machine** and click **Start**. (Join a network is for a second computer: see [Hub and machines](hub).)
3. Paddock offers to pair your phone. Click **Skip** if you want to do it later.
4. Paddock then lists the conversations your agent programs already had on this machine (Claude Code's, Codex's…). Import them, or close the dialog.

You land on the [Overview](overview).

> Just looking? **Look around a sample workspace first** opens a sample team where nothing runs. The [live demo](/#manage) on the home page is the same.

## 2. Give it something to run on {#pool}

Open **Quotas** in the sidebar.

- Under **Found on this machine** you see the sign-ins of the agent programs on this computer (your Claude Code login, your Codex login…). Turn on **Add to the pool** for the ones Paddock may use.
- Or click **Add subscription**: sign in to an account through Paddock, or paste an API key or a coding plan's key.

You can also skip the pool: an Agent set to use its own sign-in talks to its vendor directly. More in [Quotas and the pool](subscriptions).

## 3. Start one Agent {#start}

1. Press <kbd>⌘N</kbd> (<kbd>Ctrl</kbd>+<kbd>N</kbd> on Windows and Linux), or the **＋** beside **Projects** in the sidebar. The **＋ New** menu opens.
2. Choose **New conversation**. (No project yet? Under **New project**, **Open a folder…** adds one: a folder on the machine the agents run on. A git repository is best: each Agent then works in its own [worktree](worktrees).)
3. Pick the **Project** and the **Agent program**, and write what it should do.
4. Click **Start**. The conversation opens, with the program's default model and mode from **Agent programs**. Change either under the composer: **Ask before changes** asks before each edit and command, **Bypass** runs on its own. See [Conversations](conversations#composer).

![The ＋ New menu: a new conversation, a blank Agent, a new project](/img/docs/newtask-en.jpg)

## 4. Approve a change {#approve}

When the Agent wants to run a command or edit a file it may not touch by itself, a card appears in the conversation with what it wants to do (a command, or the diff of an edit).

- **Allow once** lets this one through. The arrow beside it has **Always allow** for the same kind of request.
- **Deny** refuses it; the Agent is told and goes on.

The same requests wait in **Needs you** on the Overview, in the approvals column of the Team board, and on your phone.

## 5. See it on the board {#board}

Open **Team board**. The **Graph** shows your team: the Agent, what it is doing, and a badge when it waits for you. Double-click it to go back to its conversation. More in [Board and Graph](board).

## Next {#next}

- Add a second Agent under the first, or build a team on the Graph: [Teams](teams).
- Let work start by itself: [Plan and rules](rules).
- Approve from your phone: [Phone](phone).
