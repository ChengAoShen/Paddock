# Conversations

A conversation is one Agent's work: its messages, the steps it took, the files it changed and the approvals it asked for. Conversations live in the sidebar's project tree (project → task → member); open one there, from **All conversations**, from the Overview or from the Team board.

![A conversation waiting for approval](/img/docs/conversation-en.jpg)

## The header {#header}

- Its avatar, its name, its state and its role; under the name, its task; under that, the **program · model · machine** and how full its context is. Hover the line for its branch, tokens and account.
- When the context is over 80 %, **Compact now** shows beside the bar.
- On the right: **Changes · N** opens the files it changed, **Side question** asks about the work without interrupting it, and **Background · N** shows only while it has background tasks. In a narrow column these go into the **⋯**.

## The ⋯ menu {#menu}

| Group | Items |
|---|---|
| Conversation | Find in conversation, Rename…, Export…, Deliverables, Undo last turn, and Branches when it has some |
| Team | Add an agent…, Add an advisor…, When done, automatically… |
| Codex (Codex conversations only) | Review…, Set a goal… |
| End | Stop this turn, Put to sleep (or Wake), Stop the whole team, Archive, Delete… |
| More | Fork…, Split into lines…, Merge into lead, Open terminal, and its worktree: Archive worktree, Delete worktree, Pin worktree |

**Open terminal** opens the Agent's own interface, or a shell in its folder, in the panel under the page. **Fold finished turns** is a setting now, in **Settings › General**.

## Side by side {#columns}

The conversation area is a row of columns, one conversation each.

- A plain click replaces the current column. <kbd>⌘</kbd>-click, or **Open beside**, opens another column to its right. Every column has its own header, the same height, with its text starting at the same line.
- There is no limit and there are no tabs. When the columns do not fit, the row scrolls sideways and a bar under it shows every column; drag along it or click a part.
- <kbd>⌘W</kbd> (or **Close this column** in the **⋯**) closes the current column, <kbd>⌥⌘←</kbd> and <kbd>⌥⌘→</kbd> move between columns, <kbd>⌃Tab</kbd> goes round them.
- Open columns come back after a restart.

## Writing to the Agent {#composer}

The composer stays at the foot of the page; the messages scroll above it. Under it are the conversation's **program**, **model**, **mode** and **reasoning effort**. The modes:

| Mode | What the Agent does |
|---|---|
| Ask before changes | Asks before each edit and command |
| Auto-allow edits | Edits go ahead, commands ask |
| Read-only plan | Reads and plans; changes nothing |
| Bypass | Runs on its own; nothing asks |

<kbd>⏎</kbd> sends. Attach images and files by dropping or pasting them; type `@` to mention a file or an Agent, `/` for the program's commands.

## While it works {#working}

- The composer's row says how long it has worked ("Working for 2 min 52 s"), with **Stop**. <kbd>Esc</kbd> also stops it.
- A message you send while it works is **queued** for its next turn. Programs that can take a message mid-turn can be **steered** instead: the button beside Send says which <kbd>⏎</kbd> does, and <kbd>⌘</kbd><kbd>⏎</kbd> does the other. Which one <kbd>⏎</kbd> does is set in **Settings › General**.
- Queued messages wait in a tray over the composer: **Send now**, **Edit**, move up or down, remove.
- A stopped conversation has **Resume**.

## Approvals {#approvals}

A request is answered on its own card in the conversation: **Allow once**, the arrow beside it for **Always allow**, or **Deny**. When the card is out of view, a line over the composer points to it. The same requests wait on the Overview, the Team board and your phone.

## Branching out {#branch}

- **Fork…**: a new conversation with its own copy of the files, on the same program and model or on others.
- **Rewind to here** (under one of your messages) and **Undo last turn**: the conversation and the files go back. The later part is kept as a branch.
- **Split into lines…** (<kbd>⌘⇧S</kbd>, or right-click a message): the conversation becomes several lines of work, each with only the context it needs, each given to a suitable Agent. Finished lines report back.
- **Side question** (<kbd>⌘⇧B</kbd>, or `/btw` in the composer): ask about the work in a panel beside it without interrupting it.

## Goal {#goal}

A goal is one sentence the Agent keeps working on until it says the goal is met. In a Codex conversation, **Set a goal…** is in the **⋯**'s Codex group; a [rule](plan) can set a goal for any program. Add a **check command** and the goal counts as met only when it exits 0 in the conversation's folder; otherwise the last lines of its output go back to the Agent. The goal and its round show over the composer, where it can be paused, resumed or stopped.

## After each turn {#turn}

Each answer ends with a line of the files the turn changed, with lines added and removed, and **Review** at its end: see [Teams](teams#review). Finished turns are folded to their answer; turn that off in **Settings › General**.

## Out of allowance {#allowance}

When no account in the pool can serve the model, the turn ends with "Out of allowance, back at 23:05" and a card says who rests and until when. At that time Paddock tells the Agent to go on, by itself. **Stop waiting** cancels it. Another account is used at once when there is one.

<kbd>⌘F</kbd> finds text in the conversation.

## All conversations {#all}

**All conversations**, under the sidebar's tree, lists every one, archived ones too. They stand under their projects, and one started by another stands a step in under it, as in the sidebar; projects and conversations fold. Search the text of all of them, or filter by project, agent, machine, time and status: the grouping stays.

![All conversations, by project](/img/docs/conversations-en.jpg)

## Projects {#projects}

The sidebar's tree groups conversations by project, the folder they work in. A project is listed only while it has a conversation or a team on the lists. A project's **⋯** (or a right click) has:

- **Worktrees…**: every worktree of the project, and its setup command. See [Worktrees](worktrees#project).
- **Remove from list…** archives its conversations. The files on disk stay; the conversations can be restored from **All conversations**.

A project whose folder was deleted stays only while something in it is at work. It is marked **Folder no longer exists**, and nothing new can be started in it. A folder on a disk that is not connected is not a deleted one: the project stays, marked **Disk not connected**, with nothing new started in it until the disk is back.
