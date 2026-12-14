# Board and Graph

**Team board** shows every team at once, in three views, with the approvals beside them. Switch views with the buttons at the top left of the board; filter by project, status, agent type or machine. **New** opens the Graph's [＋ New menu](teams#drafts).

## Graph {#graph}

![The Graph: leads, their workers and sub-agents, approvals on the right](/img/board-hd-en.jpg)

Who leads, which workers and sub-agents it sent out, and what they told each other.

- **Click** a card to select it: a panel at the side shows its program, model, state and goal, the Program and Model choices, its hand-off history and common actions. A dashed card is a draft: see [Build a team on the Graph](teams#drafts).
- **Double-click** opens its conversation; <kbd>⌘</kbd>-click opens it beside the current one; right-click opens its menu.
- **Drag** a card to move it and everything under it.
- **Zoom** with <kbd>⌘</kbd><kbd>+</kbd> and <kbd>⌘</kbd><kbd>−</kbd>; <kbd>⌘0</kbd> fits the whole graph, <kbd>⌘1</kbd> is 100 %. Zoomed out you see status dots; from 55 % each card shows its name, model and what it is doing.

## Timeline {#timeline}

![The Timeline](/img/timeline-hd-en.jpg)

What each Agent did and when, how long it waited for approval, and where it got stuck. Good for looking back over a long task. <kbd>⌘</kbd><kbd>=</kbd> and <kbd>⌘</kbd><kbd>−</kbd> zoom in time, <kbd>⌘0</kbd> fits it all.

## Columns {#columns}

![The board's columns](/img/columns-hd-en.jpg)

Agents as cards in columns by state: **Needs you**, **Working**, **Queued & idle**, **Done**, and **Stopped** when there are stopped ones. Manage them like tickets.

## Approvals and team messages {#side}

The column on the right has two tabs.

- **Approvals**: every Agent's waiting requests, grouped by team and Agent, with **Allow all** and **Deny all** per Agent. Dangerous ones are marked, and the Secretary Bot's advice, when it is on, sits on the card with **Take it**. With the keyboard: <kbd>↑</kbd> <kbd>↓</kbd> select, <kbd>⏎</kbd> allows once, <kbd>⌘</kbd><kbd>⏎</kbd> always allows, <kbd>⌫</kbd> denies.
- **Team messages**: what the Agents of a team said to each other. You can write to the team too, and `@` an Agent.

The Secretary Bot is not a tab here: it is pinned on top of the sidebar's project tree and has its widget on the [Overview](overview#secretary).

The column folds to a thin edge that still shows how many approvals wait.

The bar along the bottom shows the pool's quotas at a glance.

## On the phone {#phone}

The **Board** tab has a large title with a filter and **New team**, and four views under it: **Needs you**, **Graph**, **Timeline** and **Columns**.
