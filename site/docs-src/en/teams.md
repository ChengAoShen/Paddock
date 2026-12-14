# Teams

A team is a group of Agents on one task. Every conversation belongs to one, even a single Agent's.

![The ＋ New menu: a new conversation, a blank Agent, a new project](/img/docs/newtask-en.jpg)

## The ＋ New menu {#start}

All new work starts from one small menu, **＋ New**. <kbd>⌘N</kbd>, the **＋** beside **Projects** in the sidebar, **New** on the Team board, the command palette, a project's menu and an Agent's **Add an agent…** all open it, over the page you are on. Type to search it.

| Item | What it makes |
|---|---|
| Add an agent… | (opened from an Agent) a teammate that works under it and reports to it |
| New conversation | One Agent in a project, with a program and a first message; it starts at once |
| Blank Agent | A draft on the Graph that you set up, then launch |
| From template | The drafts of a team you saved |
| New project › Open a folder…, New empty folder…, Clone a git URL… | A project, with a draft Agent in it |

A new Agent starts with its program's defaults from **Agent programs**: model, mode and effort.

## Build a team on the Graph {#drafts}

On the [Graph](board#graph), a team can be laid out before anything runs. The Graph has its own **＋ New** menu: from the toolbar's **New**, the **＋** beside a project's title, the **＋** at a card's corner (under that Agent), or a right click on the background (there). Its **From template** has **Single**, **Lead + workers**, **Executor + advisor** and **Versions** besides your own, and typing a program or a role ("Codex", "reviewer") offers a draft of it.

- A right click on the background puts a draft there: under the lead of the tree you clicked in, or a new tree in that project. **Blank Agent** does the same.
- A draft is a dashed card. It runs nothing and uses no quota until it is launched. Select it to edit it in the side panel: name, program, model, mode, effort and machine, folder, duty, what it may do (start teammates, merge branches, read only), a first task, its role (member, reviewer, advisor) and when it sleeps.
- A draft's menu: **Launch**, its role, **Add an advisor for it…**, **Delete draft**. A tree with drafts has **Launch** in its head, which starts them all.
- **Save as template…** in an Agent's menu keeps the team's shape; it then shows under **From template** in ＋ New.

Drafts are kept by the Hub, so every device shows them. A phone only shows them.

## Permissions {#permissions}

Each Agent has one of Paddock's four modes, the same for every program: **Ask before changes**, **Auto-allow edits**, **Read-only plan** and **Bypass**. A mode a program cannot take is greyed out with the reason. An Agent starts in the program's default mode from **Agent programs**, else **Ask before changes**. Change it under the composer, or in a draft's editor.

- A new worker takes the lead's mode.
- An advisor and a reviewer only read.

## Lead and workers {#lead}

A team has one lead. The lead hands work to workers with Paddock's team tools; workers can be any program on any vendor's model, on any machine of your network. Workers report back when they are done, and the team's messages show on the Team board.

You can add an Agent under **any** Agent: the **＋** on its row in the sidebar, its menu, the list on the path at the top, the conversation's **⋯ › Add an agent…**, or the Graph.

When a member reports done, its branch merges into its lead's by itself (**Settings › Agents & teams › Merge members' branches into their lead's when done**; a lead's **⋯ › Merge into lead** sets it per team).

## Change the program or the model {#handoff}

Each Agent has two choices, **Program** and **Model**, in the same control everywhere: the conversation's composer, the Graph's side panel, and a draft's editor.

- A model the program can switch to changes **in place**, in the same conversation.
- Anything else is a **hand-off**: a new conversation takes the same seat, with the same name, role, team, queue and goal. The earlier conversation is kept as its history; the new one starts with a line "Handed over from …" that opens it.

So Claude Code can hand its seat to Codex halfway through a task, and the work goes on.

## Review {#review}

**Review** (on a turn's changed-files line, in the Changes panel, or **Review…** in a Codex conversation's **⋯**) asks for one review:

- **What**: the uncommitted changes, the changes against a branch, or one commit.
- **Who**: the Agent itself (with its program's own review command when it has one), another Agent of the team, or a new reviewer with a program and model you pick. By default, an Agent of the team on another vendor's model, else itself.

Another Agent's findings come back as a review card with **Send back**, which gives them to the author as its next message.

A **reviewer** member (a role set on the Graph) reviews the work of the Agent above it each time that one reports done; its findings go back by themselves, at most N rounds (2 by default). After the last round the report goes through, marked.

## Best of versions {#versions}

A versions team gives one task to several Agents. Each works in its own worktree on its own branch, all made from the same snapshot. **Compare versions…** in the lead's menu (its row in the sidebar, or its card on the Graph) shows them side by side: program, model, branch, commits, files, lines added and removed, its report and the files changed. **Keep this one** merges that version into the lead's branch; the other versions' folders are archived, and their branches and conversations stay.

## Advisor {#advisor}

An advisor is a stronger model that only reads. The team's Agents consult it when they need to, and you can **Ask the advisor…** from its card. Any team's lead can **Add an advisor…** (in the conversation's **⋯**).

## Finished members sleep {#sleep}

A member that has reported and sat idle for 30 minutes has its program stopped, to free the machine. Its conversation stays, and the next message to it (from the lead, a teammate, a review or you) wakes it. The lead, the Secretary Bot, advisors and conversations you started yourself never sleep. Change the time in **Settings › Agents & teams** (0 turns it off).

Each member works in its own git worktree. A finished member's worktree is removed when its branch merged cleanly into its lead's, unless it holds work that would be lost; see [Worktrees](worktrees#rules). **Clean up finished members' copies…** in the lead's menu lists each finished member's worktree and what removing it would lose, and removes only what you tick.
