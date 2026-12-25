# Overview and the Secretary Bot

**Overview** is the first page of the sidebar: a grid of widgets, each a small view of one page. Click a widget and its page opens; a row or a button inside it goes straight to that item, or does the thing in place (**Allow** an approval, for one).

![The Overview: Secretary Bot, Needs you, Quota, Running, Organization, Where requests go, Plan](/img/docs/overview-en.jpg)

## The widgets {#widgets}

| Widget | What it shows |
|---|---|
| Secretary Bot | What it said last, its suggestions, and a line to write to it |
| Needs you | Waiting approvals and questions, grouped by Agent, with **Allow all (low risk)** |
| Reports | The reports you have not read: what you asked for, what came of it, what is left for you |
| Quota | Each account's 5-hour and weekly windows, with when they reset |
| Running | Each task at work: its step, what the lead does, who waits for you |
| Organization | Projects and tasks, or one project's lead and members; drag to pan, scroll to zoom |
| Where requests go | Today's requests by account; wide enough, the flow from agent to account |
| Timeline | Each Agent's lane today, with a line for now |
| Plan | The next 7 days: deadlines, quota resets, the rules' next runs |
| Deliverables | The files, pages and images agents handed you |
| Devices | Machines online out of all |
| Board columns | How many Agents are in each column |

A widget shows more as it grows: at 1×1 a number and one line, wider and taller the full list.

## Reports {#reports}

**Reports** in the sidebar says what each piece of work came to, so you need not read the conversation.

![Reports: a list by project, and the report chosen beside it](/img/docs/reports-en.jpg)

- **The list**: what needs you first, then every report under its project, newest first. A blue dot is one you have not read.
- **A report**: its title is what you asked for. Under it are the **Result**, **How it was done** and what is left **For you**, then the files it changed, what it delivered, and the Agent's whole reply.
- The Agent writes these lines itself as it finishes, which uses a little allowance. When it wrote none, as for work from before 0.0.29, they are taken from its reply.
- **Reply…** answers it where it stands and the Agent goes on. **Open conversation** shows everything.
- In a narrow window and on the phone the list comes first; a report opens as a page of its own.

## Edit the layout {#edit}

Click **Edit** at the top right.

- Drag a widget to move it. Dropped on a widget of the same size, the two swap; otherwise the others move down to make room, and the grid closes up.
- Drag a widget's corner to resize it; it snaps to the grid.
- The **−** at a widget's corner removes it.
- **Add widget** lists every widget with a preview and its sizes; a new one goes into the first space it fits.
- **Reset to default** brings back the first layout. **Done** leaves edit mode.

Each device keeps its own layout. The computer's grid has 6 columns, the phone's 2.

## The Secretary Bot {#secretary}

The Secretary Bot is a standing Agent with a long memory. It watches every team, tells you what needs you, and puts its advice on approvals (**Take it** applies it). It sits on top of the sidebar's project tree, pinned, and in its Overview widget. On the computer, what you type in the widget goes to it; on the phone the widget only shows its last reply, and a tap opens its conversation.

It is **off by default**, because it keeps using quota while it is on. Turn it on in **Settings › Secretary Bot**.

- It needs a subscription: with no subscription account on **Quotas**, the switch is greyed out, says **Add a subscription to turn it on**, and offers **Add subscription**. The Hub refuses to turn it on too.
- If every subscription is removed after it is on, it stays on and reports that there is no quota left.
- While it is off, its sidebar row and its widget say **Not on**, with a button to turn it on, or to add a subscription first.

Without the Secretary Bot, what you type in the Overview starts a new conversation with it as the first message.
