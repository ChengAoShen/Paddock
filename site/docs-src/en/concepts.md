# Concepts in one page

Seven words, and the machine that keeps them. Everything in Paddock is built from these.

## Team {#team}

A group of Agents working on one task. You pick its shape when you start it:

- **Single agent**: one Agent; the sub-agents its program opens show under it.
- **Lead + workers**: a lead hands out work to workers of any vendor.
- **Best of versions**: several Agents each make a version; the lead compares them and keeps or merges the best.
- **Executor + advisor**: a fast Agent works, a stronger read-only model advises it.
- **Pipeline**: stages in order, each handing over to the next.

A team has exactly one lead. You can add an Agent under any Agent of a team. See [Teams](teams).

## Agent and its place {#agent}

An Agent is a seat in a team: its name, role, who it reports to, who reports to it, its queue, its goal and its folder. The **program** (Claude Code, Codex…) and the **model** are two choices for that seat. Changing either does not disturb the work: a model the program can switch to changes in place; anything else is a hand-off, where a new conversation takes the same seat and the earlier one becomes its history.

## Conversation {#conversation}

The work going on in a seat: one program's session, on one machine, in one folder or worktree. A conversation can be forked, rewound to an earlier message, split into lines of work, and asked a side question without interrupting it. See [Conversations](conversations).

## Goal {#goal}

One sentence the Agent keeps working on until it is met. Claude Code and Codex use their own goal feature; other programs get Paddock's rounds (up to 10 by default, then it pauses). A goal can carry a check command: the goal counts as met only when that command exits 0.

## Review {#review}

One action: "look at these changes". You choose what (uncommitted changes, against a branch, one commit) and who (the Agent itself, another Agent of the team, or a new reviewer). Another Agent's findings come back as a card with **Send back**. A team member can also carry the rule "when done, X reviews, at most N rounds".

## Rule {#rule}

Work that starts by itself: **when** (a time, a push, a pull request, a failed CI run, files changing, a webhook, an Agent finishing) → **where** (an Agent that is there, or a new team in a folder) → **what** (a task, a goal, a hand-over, a review). Rules run on the Hub. See [Rules](rules).

## Pool {#pool}

The accounts Paddock sends model requests through: subscriptions you signed in to through Paddock, API keys, coding plans, local models, and any program's own sign-in you switched on. A gateway on the Hub picks a model and an account for each request and moves to the next account when one runs out. See [Subscriptions and the pool](subscriptions) and [Routing and groups](routing).

## Hub {#hub}

The one machine that keeps the Agents, conversations, rules and the pool. With one computer, that computer is the Hub. Other machines run Agents for it; phones and other laptops pair with it to follow along and approve. See [Hub and machines](hub).
