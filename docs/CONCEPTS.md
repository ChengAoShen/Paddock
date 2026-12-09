# Concepts

Paddock runs coding agents (Claude Code, Codex, Kimi Code, OpenCode and others) on your machines as teams, with every subscription in one pool. This page names the things you work with. Routing is in [ROUTING.md](ROUTING.md), the programs in [AGENTS.md](AGENTS.md), the interface in [INTERFACE.md](INTERFACE.md), the code in [CODE.md](CODE.md), machines and phones in [DISTRIBUTED.md](DISTRIBUTED.md) and [HUB.md](HUB.md).

The rule behind all of it: what a program can do itself (its own goal, its own review command, its sub-agents, its web search), Paddock passes through and shows. Paddock builds only what crosses programs: teams, the pool and routing, hand-offs, and devices.

## Team

A team is the agents working on one task. It is made with a shape:

- **Single agent**: one agent; its program's own sub-agents hang below it.
- **Lead + workers**: a lead that delegates parts to agents of any vendor.
- **Versions**: N agents each do a version; the lead compares and picks or merges.
- **Executor + advisor**: an agent works; a stronger, read-only model advises it.

A team has one lead. Agents can be added under any agent of the team (the sidebar row's "＋", its menu, the path's list, the Graph). Code: `internal/team/teams.go`.

## Place

A place is a seat in a team: its name, role, parent, children, queue, goal and folder. The program and the model are choices of the place, made with one control (the seat picker, `app/nui/seatpick.go`) in the conversation, on the Graph's panel and in a new task.

- A model the program can switch to is changed in place, in the same conversation.
- Any other choice (another program, or a model the program cannot take) is a hand-off: a new conversation takes the same place, and the old one becomes its **hand-off history** (role `history`, below the one that took over). A conversation that was handed off cannot be handed off again or resumed (`internal/team/ops.go`, `handoff.go`).

So changing the model or the program does not change the work the place is doing.

## Conversation

A conversation is the work going on in a place: one agent session of one program on one machine, in one folder or worktree. It can be forked (a copy from a message, with its own worktree), rewound (files and conversation back to before a message), split into several lines of work, and asked a side question that does not interrupt it.

## Goal

A goal is one sentence an agent works on until it is met; one per conversation (`internal/agentd/goal.go`).

- **The program's own goal** where the program has one (Claude Code's `/goal`, Codex's `/goal`): Paddock sets it and shows the state the program reports.
- **Paddock's rounds** for every other program: the goal goes as a prompt, and after each turn Paddock sends the next round, up to 10 rounds by default, then pauses.

The agent says when it is done: its last reply ends with the line `GOAL DONE`, or `GOAL BLOCKED: <why>`. Silence never makes a goal done. A program's goal that stops without either line is paused as **unconfirmed**.

A goal may have a **check command**, run in the conversation's folder once the agent says it is done. Only exit code 0 makes the goal done; otherwise the command's last lines go back to the agent with the next round, and after the round limit the goal pauses.

A goal waits (does not fail) while the pool has no allowance for its model.

## Review

A review is one action: "look at these changes" (`internal/team/review.go`).

- **What**: the uncommitted changes, the changes against a branch, or one commit.
- **Who**: the agent itself, another agent of the team, or a new reviewer of a chosen program and model. By default, an agent of the team on another vendor's model, else the agent itself.
- The agent itself uses its program's review command where the program has one (Codex `/review`, Claude Code `/code-review`). For anyone else Paddock sends the diff with a short brief.
- Another agent's findings come back as a review card in the author's conversation. **Send back** gives them to the author as its next message.

A team's agent can carry the rule **"when done, X reviews, at most N rounds"** (default 2). When the agent reports done, X reviews; findings go back by themselves; after N rounds the report goes through, marked. The advisor's old "review before done" switch is this rule with the advisor as X.

The **Review** button sits on the line of files a turn changed. `paddock review` does the same from the command line.

## Automatic rule

A rule starts work by itself: **when** → **where** → **what** (`internal/workflow/rule.go`, the Rules page, `paddock rule`).

- **When**: a schedule (cron, with a time zone and what to do about runs missed while the machine slept: skip, once, or all up to 5), new commits on a branch, a GitHub pull request opened or CI failed (polled, default every 5 minutes), files changed, a webhook, a watched PR, CI run or deploy (until it ends), or a place finishing its work.
- **Where**: an existing place (the work follows hand-offs to whoever has the place now), or a new team of a shape in a folder.
- **What**: a task, a goal, a hand-off of the finished place's result, or a review.

Rules run only on the Hub, so the Hub's machine must be on. A rule's last run still going skips the next firing unless overlap is allowed; a cooldown can space runs. **Loop guard**: when rules hand work to each other, a rule that has already fired in the chain does not fire again once the chain is 3 long (A → B → A → stop). A place's finished work cannot go back to the same place, except as a review by another agent.

Schedules, event triggers and watches of older versions were turned into rules.

## Pool and the programs' own sign-ins

The **pool** is the accounts Paddock routes model requests to: subscriptions signed in through Paddock, API keys, coding plans, local models. See [ROUTING.md](ROUTING.md).

A program's **own sign-in** on a machine (your own Claude Code or Codex login, Antigravity's, Copilot's) is not in the pool unless you turn on its switch on the Subscriptions page (`config.OwnLogins`). So a `/login` in the program itself does not change who the pool is. A **direct** conversation does not use the pool: its program uses its own sign-in.

## Sleeping members and worktree clean-up

A team member that a lead delegated to is its own process and, in a repository, its own worktree (`internal/team/reclaim.go`).

- **Sleeping**: a member (not a lead, the secretary, an advisor, or a conversation you started) idle with nothing pending for 30 minutes is stopped. Its conversation stays; the next message to it (from its lead, a teammate, a review or you) wakes it. The time is set in Settings (Teams); 0 never stops one.
- **Worktrees are never removed by themselves.** *Clean up finished members' copies…* lists each finished member's worktree with what removing it would lose; only clean, fully merged ones are ticked by default, and only the ticked ones are removed. Purging a deleted conversation removes its worktree only when it is clean and merged.
