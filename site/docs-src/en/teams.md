# Teams

A team is a group of Agents on one task. Every conversation belongs to one, even a single Agent's.

![Starting a team: project, team shape, prompt, program and model, permissions](/img/docs/newtask-en.jpg)

## Start a team {#start}

Press <kbd>⌘N</kbd> and pick a **team shape**:

| Shape | How it works |
|---|---|
| Single agent | One Agent and the sub-agents its program opens |
| Lead + workers | A lead hands out work to workers of any vendor |
| Best of versions | Several make a version, the lead picks the best |
| Executor + advisor | A fast Agent works, a strong one advises |
| Pipeline | Stages in order, handing over by themselves |

The same page also starts **Work toward a goal** (one Agent until the goal is met) and an **Automatic rule** (see [Rules](rules)).

If the lead fails to start, its team is removed, so a failed start leaves no empty team behind.

## Permissions {#permissions}

Each Agent's permission is chosen in its own row, from Paddock's four modes, the same for every program: **Ask before changes**, **Auto-allow edits**, **Read-only plan** and **Bypass**. A mode a program cannot take is greyed out with the reason. A row starts in the program's default mode from **Agent programs**, else **Ask before changes**.

- With more than one Agent, **Set all** gives every Agent one mode.
- A new worker takes the lead's mode.
- An advisor and a reviewer only read: their rows show it and cannot be changed.

## Lead and workers {#lead}

A team has one lead. The lead hands work to workers with Paddock's team tools; workers can be any program on any vendor's model, on any machine of your network. Workers report back when they are done, and the team's messages show on the Team board.

You can add an Agent under **any** Agent: the **＋** on its row in the sidebar (**Add an agent under it…**), its menu, the list on the path at the top, or the Graph.

## Change the program or the model {#handoff}

Each Agent has two choices, **Program** and **Model**, in the same control everywhere: the conversation's composer, the Graph's side panel, and a new task.

- A model the program can switch to changes **in place**, in the same conversation.
- Anything else is a **hand-off**: a new conversation takes the same seat, with the same name, role, team, queue and goal. The earlier conversation is kept as its history; the new one starts with a line "Handed over from …" that opens it.

So Claude Code can hand its seat to Codex halfway through a task, and the work goes on.

## Review {#review}

**Review** (on a turn's changed-files line, the Changes panel, or the **⋯**) asks for one review:

- **What**: the uncommitted changes, the changes against a branch, or one commit.
- **Who**: the Agent itself (with its program's own review command when it has one), another Agent of the team, or a new reviewer with a program and model you pick. By default, an Agent of the team on another vendor's model, else itself.

Another Agent's findings come back as a review card with **Send back**, which gives them to the author as its next message.

**Add a review…** (in the conversation's **⋯**, or the **Add a review** switch when you start a team) puts a rule on a team member: when it reports done, the reviewer looks and its findings go back by themselves, at most N rounds (2 by default). After the last round the report goes through, marked.

## Advisor {#advisor}

In **Executor + advisor**, the advisor is a stronger model that only reads. The executor consults it when it needs to, and you can **Ask the advisor…** yourself. Any team's lead can **Add an advisor…**.

## Finished members sleep {#sleep}

A member that has reported and sat idle for 30 minutes has its program stopped, to free the machine. Its conversation stays, and the next message to it (from the lead, a teammate, a review or you) wakes it. The lead, the Secretary Bot, advisors and conversations you started yourself never sleep. Change the time in **Settings › Teams** (0 turns it off).

Each member works in its own git worktree. Paddock never deletes one by itself: **Clean up finished members' copies…** in the lead's menu lists each finished member's worktree and what removing it would lose, ticks only the clean, merged ones, and removes only what you tick.
