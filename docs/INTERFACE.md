# Interface rules

The rules the desktop interface follows as it ships. The phone and iPad layouts are their own and are not changed by desktop work. Code: `app/nui` (shared parts), `app/nui/pages/*` (one package per page).

## Standing rules

- **Small changes.** What the owner has not called wrong stays as it is; a fix changes the point named, not the page around it. Research that proposes redesigns is not the product.
- **Position, not material.** When something covers text, its place is wrong; the glass material stays.
- **One menu.** A row's or a card's "⋯" and a right-click on it open the same menu.
- **A page's main action sits in the page's filter row**, not beside the title.
- **No drag to reorder** columns, panes or rows. (Dragging a Graph card, the column bar and the terminal panel's edge are the drags there are.)
- **Words**: every string has its Chinese entry; empty states are one plain sentence; long names truncate with a tooltip; the UI says Agent, machine, Subscriptions, conversation (zh: Agent, 机器, 订阅, 对话; modes 改动前询问 and 免审批 / Bypass).
- **Sideways scrolling.** The window takes every sideways scroll nothing else took, so a trackpad swipe never goes back or forward by accident (`frame.go`). Anything that scrolls sideways (code blocks, diffs, the route log, the timeline, the row of columns) takes the sideways scrolls over it with the one helper, `nui.ScrollX` / `nui.Sideways` (`scrollx.go`); one that cannot move passes the scroll on to the row around it. Markdown tables do not scroll sideways: the toolkit's table gives no hook for it.
- **Widths**: pages are checked at 1440 and about 1000 wide, in Chinese and English (`TestPageShots`, see [CODE.md](CODE.md)).

## Conversation page

- **Actions under a reply.** Each message has a quiet row of icons in the flow under it, as the Claude app has it: Copy; Edit & resend and Rewind on the person's messages, Split out on the agent's; Fork; the menu; and how long ago. The person's row is at the right, under their bubble. Nothing floats over the next message (`actions.go`).
- **Strips above the composer**, each taking no room when it has nothing to show (`dock.go`): a line pointing to the approval waiting (what it asks, how many more, *Show*); the agent's plan in one line; the queue of messages for the next turn (Send now, Edit, up, down, remove; *Resume* when paused); the work strip: "Working for 1 min 12 s · Running go test ./…" with Stop, or why and when it retries, and the goal with its round and buttons.
- **Approvals are answered on their card** in the conversation. The line above the composer only points there; it has no Allow or Deny. In columns, the line is on the waiting agent's column and on its lead's.
- **Finished turns fold only when chosen** ("Fold finished turns" in the page's ⋯, off by default). A folded turn shows the person's message, "Worked for 4 min ›", and the last reply with any error, waiting approval or deliverable. The last turn never folds.
- Under a finished turn's answer, one line lists the files it changed with lines added and removed, and ends with **Review**.
- Under the name, one muted line: program · machine · branch · tokens · account (where room is short the last parts go, whole); the program and model are the composer's seat picker pill. Out of allowance is one card: who rests until when, with Stop waiting.

## Columns

- The conversation area is a row of columns, one conversation each (`pages/session/columns.go`). ⌘-click (or *Open beside*) opens one to the right of the focused column; a plain click replaces the focused one.
- **No tabs and no limit.** Columns share the width while each is at least 520 wide (the composer's wide layout); past that each is 520 and the row scrolls sideways. Two share a 1440 window; a third scrolls.
- **The bar**: when the columns overflow, a glass strip under the row has one segment per column (the focused one accented, a dot where an agent works or waits for an approval) and a frame on the part in view. Dragging along it scrolls the row; a click on a segment focuses that column.
- **Keys**: ⌘W closes the focused column (with one left, ⌘W is the window's again); ⌥⌘← and ⌥⌘→ move the focus; ⌃Tab and ⌃⇧Tab go round. A column's ⋯ has *Close this column*.
- The columns open are kept between launches. No reordering by drag: close and open again.

## Sidebar

- The tree is project › team (named by its task) › teammates › sub-agents. A conversation that was handed off is not a row: it is the history of the one that took over.
- **Folding**: a team is folded unless you opened it, it is on the path to the conversation shown, or something under it waits for you. A folded row shows how many are under it and their most urgent state. Finished and sleeping members fold into one quiet "N finished" row.
- **Order**: rows sort by class (waiting for you, at work, the rest), and a row moves only when its class changes, never while the pointer is over the tree. Projects keep the place they were first seen at.
- **Filter**: a box over the tree (⌘⇧F) narrows it to rows whose name, task, program or state match; the rows above them stay. Escape clears it.
- Hovering a row shows "＋" (add an agent under it) and "⋯"; right-click gives the same menu. The conversation shown is scrolled into view.
- A sub-agent the program runs itself opens its parent's conversation at its card.

## Path lists and ⌘K

- Each part of the top bar's path opens a list (`crumbs.go`): the project lists its teams and its board; the team lists its agents as a small tree; the agent lists the agents beside and under it, and adding one under it. A row opens its conversation; ⌘-click opens it beside.
- ⌘K (`palette.go`) searches actions, pages, agents (sub-agents too) and every conversation's messages. Scopes: `@` agents, `#` projects, `>` actions. Empty, it shows the eight conversations updated last.

## Graph

- **Click** selects a card and shows its panel; **double click** opens the conversation; ⌘-click opens it beside; right-click opens the card's menu; a drag moves a card and its subtree.
- **The panel** docks at the right edge, 300 wide, while a card is selected (the canvas narrows, so the panel covers no card): program, model, state, goal, the seat picker, hand-off history and actions. Where the Graph area is under 780 wide (and on a phone) the card's sheet shows instead (`graph/panel.go`).
- **Zoom levels** (`graph/view.go`): below 25 % icons and state; from 25 % the icon and name; from 55 % the card's three lines (name, model, what it is doing); above 150 % more detail. The card's box is the same at every level.
- **The floor**: the page's own fit stops at 60 %, so the board opens with the cards' lines showing; a larger board is panned. The person's *Fit* can go lower. Selecting a card changes no zoom.
- **The right column** (approvals, team messages, the secretary) folds to a narrow edge with the count of approvals waiting. It folds only when the person folds it, and that is kept.
- **Not changed on purpose**: colours, folding rules, what a card is, the layout, and the right column stays separate from the panel.

## Deliverables

- By default the page shows what agents presented. *Other files* adds what tools wrote by themselves. Files in dependency, build and hidden folders are not recorded at all (`internal/team/deliverables.go`).
- One row: filter by type, project and conversation, find by name, sort by time, type or name.
- One menu on "⋯" and right-click: open, show in Finder, copy path or link, open its conversation, download, rename, remove.
- **Rename** changes only the name shown in Paddock; the file keeps its name. **Remove** hides it from the list, with Undo; the file is never touched.
- A file gone from disk shows the copy the Hub saved, and says so. Web pages and links open in the browser. A conversation's ⋯ opens its deliverables.

## Subscriptions

- One list of cards; this machine's own sign-ins come first, each with its *In the pool* switch (out: dimmed, saying who is signed in there). *Add subscription* sits beside the type filter.
- A card: the account's name on one line; its requests; one line per usage window (name, bar, percent, when it resets; a narrow card keeps the time in the bar's tooltip); a balance as its amount. A Claude account whose runs fell back to `-p` says so in one line.
- Cards sort by shape: two windows or more, one window, a balance or none, then local ones; a resting account keeps its place. The header's money reads "At API prices".
- How accounts take turns (the strategy) is set here, per provider.
