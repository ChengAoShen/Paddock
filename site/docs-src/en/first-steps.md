# First five minutes

From a fresh install to one Agent at work, with you approving its first change. You need at least one agent program on the machine (Claude Code, Codex or another): Paddock can install the common ones.

## 1. Open Paddock {#open}

1. The first screen says what Paddock is. Click **Continue**.
2. Under **Where do your agents run?** choose **Use this machine** and click **Start**. (Join a network is for a second computer: see [Hub and machines](hub).)
3. Paddock offers to pair your phone. Click **Skip** if you want to do it later.
4. Paddock then lists the conversations your agent programs already had on this machine (Claude Code's, Codex's…). Import them, or close the dialog.

> Just looking? **Look around a sample workspace first** opens a sample team where nothing runs. The [live demo](/#manage) on the home page is the same.

## 2. Give it something to run on {#pool}

Open **Subscriptions** in the sidebar.

- Under **Found on this machine** you see the sign-ins of the agent programs on this computer (your Claude Code login, your Codex login…). Turn on **Add to the pool** for the ones Paddock may use.
- Or click **Add subscription**: sign in to an account through Paddock, or paste an API key or a coding plan's key.

You can also skip the pool: an Agent set to use its own sign-in talks to its vendor directly. More in [Subscriptions and the pool](subscriptions).

## 3. Start one Agent {#start}

1. Press <kbd>⌘N</kbd> (<kbd>Ctrl</kbd>+<kbd>N</kbd> on Windows and Linux), or the **＋** beside a project in the sidebar.
2. Pick the **Project**: a folder on the machine the agents run on. A git repository is best: each Agent then works in its own copy (a worktree).
3. Keep **Single agent**, write what it should do, and pick the program and model.
4. **Permission**, in the Agent's row: **Ask before changes** is the default unless the program has its own default. **Auto-allow edits** lets edits go ahead and asks for commands; **Bypass** runs on its own. See [Teams](teams#permissions).
5. Click **Start** (or <kbd>⌘</kbd><kbd>⏎</kbd>). The conversation opens.

![A conversation: the agent's steps, a change waiting for approval, the composer with program, model and mode](/img/docs/conversation-en.jpg)

## 4. Approve a change {#approve}

When the Agent wants to run a command or edit a file it may not touch by itself, a card appears in the conversation with what it wants to do (a command, or the diff of an edit).

- **Allow once** lets this one through. The arrow beside it has **Always allow** for the same kind of request.
- **Deny** refuses it; the Agent is told and goes on.

The same requests wait in the approvals column of the Team board, and on your phone.

## 5. See it on the board {#board}

Open **Team board**. The **Graph** shows your team: the Agent, what it is doing, and a badge when it waits for you. Double-click it to go back to its conversation. More in [Board and Graph](board).

## Next {#next}

- Add a second Agent under the first, or start a lead with workers: [Teams](teams).
- Let work start by itself: [Rules](rules).
- Approve from your phone: [Phone](phone).
