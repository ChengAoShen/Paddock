# Plan and rules

**Plan** in the sidebar is what happens by itself: deadlines, the planned start of pending work, quota resets and rules. Its two views are under one switch at the top, **Calendar** and **Rules**, and it has one button, **New plan…**. Rules run on the Hub, so the Hub's machine has to be on.

![The Plan's calendar: today and the next 7 days](/img/docs/plan-en.jpg)

## Calendar {#calendar}

Today and the next 7 days as one stream, earliest first. Days with nothing on them fold into one line. The bar at an item's left says what it is:

| Colour | What |
|---|---|
| Blue | Something scheduled: a rule's next run, a planned start |
| Red | A deadline |
| Orange | A quota reset |
| Purple | An event |

Click an item to open it in the drawer at the right. Every edit of the page happens in that drawer (a sheet on the phone).

## A new plan {#new}

**New plan…** opens the drawer:

1. **What should it do? Say it in a sentence.**
2. **When**: **At a time** (it **Repeats**, which makes a rule, or **One deadline**, which makes an event) or **When something happens** (a rule an event starts).
3. The fields that choice needs.

An event has a title, a project, its deadline, when to start (**Now**, **When quota is available**, **Before deadline**, with buffer minutes), a description and what is to be delivered. An event's drawer has **Mark done**.

With no plan at all, the page offers three templates that fill the drawer in one click: **Every morning, a summary**, **Go on when quota resets** and **Deliver by Friday**.

## Rules {#rules}

![The Plan's rules: one sentence each, with its switch, last and next run](/img/docs/rules-en.jpg)

A rule gives an Agent work by itself. Each one is listed as one sentence, its key words picked out, with its switch, when it last ran, when it runs next and how many times it ran.

A rule is one sentence in three parts, and the drawer shows that sentence as you go:

1. **When it starts**: a time, an event, or an Agent finishing.
2. **Where it works**: an Agent that is there, or a new team in a folder each time (single agent, lead + workers, a set of versions, or a pipeline).
3. **What it does**: start a task, set a goal, hand over the result, or a review.

## When {#when}

| Trigger | Starts when |
|---|---|
| At a time | Every day, on weekdays, weekly, every N hours, a cron expression, or before a deadline |
| New commits | Someone pushes to the branch |
| A pull request is opened, CI fails | GitHub says so (checked every 5 minutes) |
| Files change | Files matching the paths change |
| A deploy check fails | The deploy check command does not exit 0 |
| An agent finishes | A turn that a person or a rule started ends, or the Agent reports |
| Quota is about to expire | A subscription's window resets soon with quota left unused |
| A webhook is called | Something posts to the rule's address with its token |

A schedule uses this machine's time zone. From the command line it can also say what to do with runs missed while the machine slept: skip them, run once, or run each (at most 5).

## Safety {#safety}

- If the rule's last run is still going, the new one is skipped.
- Work that goes round the same rules 3 times stops ("A → B → A → stop"), and the list says so.
- An Agent's finished work cannot go back to itself, except to be reviewed by another Agent.
- A rule given to an Agent follows the hand-offs: the work goes to whoever sits in that seat now.

**Run now** in a rule's drawer runs it at once, as if its time or event had come; **Duplicate** makes a copy, off until you turn it on. **Recent runs** lists what happened, with a link to each conversation. A conversation's **⋯ › When done, automatically…** opens a new rule with that Agent already chosen.

On the phone, the Plan tab shows the same: each date as a small heading, each item in two lines.

From the command line: `paddock rules` (see [Command line](cli#work)).
