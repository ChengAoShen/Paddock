# Conversations

A conversation is one Agent's work: its messages, the steps it took, the files it changed and the approvals it asked for. Open one from **Conversations**, the sidebar's tree or the Team board.

![A conversation waiting for approval](/img/docs/conversation-en.jpg)

## Side by side {#columns}

The conversation area is a row of columns, one conversation each.

- A plain click replaces the current column. <kbd>⌘</kbd>-click, or **Open beside**, opens another column to its right.
- There is no limit and there are no tabs. When the columns do not fit, the row scrolls sideways and a bar under it shows every column; drag along it or click a part.
- <kbd>⌘W</kbd> closes the current column, <kbd>⌥⌘←</kbd> and <kbd>⌥⌘→</kbd> move between columns, <kbd>⌃Tab</kbd> goes round them.
- Open columns come back after a restart.

## Writing to the Agent {#composer}

Under the composer are the conversation's **program**, **model**, **mode** and **reasoning effort**. The modes:

| Mode | What the Agent does |
|---|---|
| Ask before changes | Asks before each edit and command |
| Auto-allow edits | Edits go ahead, commands ask |
| Read-only plan | Reads and plans; changes nothing |
| Bypass | Runs on its own (network and destructive commands still ask) |

<kbd>⏎</kbd> sends. Attach images and files by dropping or pasting them; type `@` to mention a file or an Agent, `/` for the program's commands.

## While it works {#working}

- A line above the composer says how long it has worked and what it is doing, with **Stop**. <kbd>Esc</kbd> also stops it.
- A message you send while it works is **queued** for its next turn. Programs that can take a message mid-turn can be **steered** instead: the button beside Send says which <kbd>⏎</kbd> does, and <kbd>⌘</kbd><kbd>⏎</kbd> does the other. Which one <kbd>⏎</kbd> does is set in **Settings › Messages**.
- Queued messages wait in a tray over the composer: **Send now**, **Edit**, move up or down, remove.
- A stopped conversation has **Resume**.

## Approvals {#approvals}

A request is answered on its own card in the conversation: **Allow once**, the arrow beside it for **Always allow**, or **Deny**. When the card is out of view, a line over the composer points to it. The same requests wait on the Team board and on your phone.

## Branching out {#branch}

- **Fork…** (in the conversation's **⋯**): a new conversation with its own copy of the files, on the same program and model or on others.
- **Rewind to here** (under one of your messages): the conversation and the files go back to before that message. The later part is kept as a branch.
- **Split into lines…** (<kbd>⌘⇧S</kbd>): the conversation becomes several lines of work, each with only the context it needs, each given to a suitable Agent. Finished lines report back.
- **Side question** (<kbd>⌘⇧B</kbd>, or `/btw` in the composer): ask about the work in a panel beside it without interrupting it.

## Goal {#goal}

**Set a goal…** in the **⋯**: one sentence the Agent keeps working on until it says the goal is met. Claude Code and Codex use their own goal; other programs get Paddock's rounds. Add a **check command** and the goal counts as met only when it exits 0 in the conversation's folder; otherwise the last lines of its output go back to the Agent. The goal and its round show over the composer, where it can be paused, resumed or stopped.

## After each turn {#turn}

Each answer ends with a line of the files the turn changed, with lines added and removed, and **Review** at its end: see [Teams](teams#review). **Fold finished turns** in the page's **⋯** folds earlier turns to their answer.

## Out of allowance {#allowance}

When no account in the pool can serve the model, the turn ends with "Out of allowance, back at 23:05" and a card says who rests and until when. At that time Paddock tells the Agent to go on, by itself. **Stop waiting** cancels it. Another account is used at once when there is one.

<kbd>⌘F</kbd> finds text in the conversation.

## Projects {#projects}

The sidebar groups conversations by project, the folder they work in. A project is listed only while it has a conversation or a team on the lists.

- **Remove from list…** in a project's menu archives its conversations. The files on disk stay; the conversations can be restored from **Conversations**.
- A project whose folder was deleted stays only while something in it is at work. It is marked **Folder no longer exists**, and nothing new can be started in it.
- A folder on a disk that is not connected is not a deleted one: the project stays, marked **Disk not connected**, with nothing new started in it until the disk is back.
