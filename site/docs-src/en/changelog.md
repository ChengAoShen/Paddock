# Changelog

What changed in each release of Paddock, newest first. Downloads are on [GitHub Releases](https://github.com/ChengAoShen/Paddock/releases).

## 0.0.33 {#v0-0-33}

*2026-12-30*

0.0.33 makes Needs you on the phone easier to act on: each item says what it is about, can be answered in place, and goes once you have seen it. On the desktop, the panels beside a conversation can be resized.

### Needs you {#v0-0-33-needs-you}

- On the phone each item is a card with what you are asked to decide, the agent's task and how far it is.
- Ordinary approvals can be denied or allowed once on the card. An agent that is stuck or stopped with an error can be replied to there.
- A dangerous operation can only be denied on its card. To allow it, open its details first.
- When an agent is stuck, failed or stopped with an error, its item goes once you open its conversation on any device, and returns when something new happens. Approvals and questions stay until you answer.

Update both the phone and the Hub to 0.0.33 to get all of this.

### Conversations {#v0-0-33-conversations}

- Drag the left edge of the panel beside a conversation (deliverables, changes, side question) to resize it. It keeps its width when you open it again.
- A deliverable's version picker no longer overlaps the buttons.

### Network {#v0-0-33-network}

- When a proxy cannot be reached, a port number containing 407 is no longer reported as a wrong user name or password.

## 0.0.32 {#v0-0-32}

*2026-12-30*

0.0.32 fixes a model menu that would not open and replies that showed as done too early, keeps the browser's controls off your pages, and installs the extension from the Chrome Web Store.

### Conversations {#v0-0-32-conversations}

- The model menu opens after you were on other pages too.
- A message sent right after a reply no longer shows as done before it is.
- A lead's header no longer shows the first message you sent. A teammate's task still shows.

### Browser {#v0-0-32-browser}

- Pages no longer carry a "Paddock is working" label, only a border. You can turn the border off in Extensions › Browser.
- To stop the agent, click Cancel in Chrome's debugging bar at the top, or use the Paddock icon in the toolbar. This works when a page hangs too.
- Install opens the Chrome Web Store and shows the pairing code. You can still load the extension from a folder.
- When Chrome runs an older copy that you loaded by hand, Paddock says that an update is available.

If you loaded the extension by hand, open chrome://extensions after updating Paddock and press its reload button once.

### Sidebar {#v0-0-32-sidebar}

- A folded project shows the state in it that needs you most: an error, something new, work under way, or a stop half way.

### Phone {#v0-0-32-phone}

- A newer interface engine makes selecting text and moving between pages steadier.

## 0.0.31 {#v0-0-31}

*2026-12-28*

0.0.31 fixes a browser that hung, a Background list that would not open and a rewind that went too far, and trims the conversation's menu and several pages.

### Browser {#v0-0-31-browser}

- In your everyday Chrome, each conversation has its own tab group, named "Project · Name". Agents no longer take each other's pages.
- After the extension was idle and starts again, agents carry on instead of waiting.
- Opening a tab no longer fails now and then, and no messages are lost on pages with a lot on them.
- An action that gets no answer in about 75 seconds ends, and the agent is told why. A script the agent wrote may take 3 minutes.
- The Chrome extension is now called "Paddock". When it was removed or turned off, Paddock says Not connected and can install it again.
- The browser tools no longer leave temporary files in your project.

If you loaded the extension by hand, open chrome://extensions after updating Paddock and press its reload button once, so that the new version runs.

### Conversations {#v0-0-31-conversations}

- Background opens after you were on other pages too. It lists one line a task; click one for its command and output.
- Rewind goes back to the message you chose and no further. The messages go at once and the text returns to the message box.
- Stop says "Stopping…" at once.
- The ⋯ menu went from 18 items to 10. The rest is under Team and More.
- The menu under a message no longer repeats its buttons.

### Names and sidebar {#v0-0-31-names-and-sidebar}

- You can name an agent as you create it. A lead without a name is called Lead everywhere.
- A folded project shows a green ring while an agent in it works.

### Pages {#v0-0-31-pages}

- The phone's Board, Reports and conversation menu are simpler. Dangerous operations still show on the Board.
- Reports, Devices, Settings and Extensions on the desktop lost repeated titles and states that need no attention.

## 0.0.30 {#v0-0-30}

*2026-12-27*

0.0.30 fixes several things that went wrong under a finger on the phone, and makes working from afar more dependable.

### Phone {#v0-0-30-phone}

- A long draft scrolls under your finger instead of selecting text.
- The attach menu stays open after you tap +, instead of closing at once.
- Selecting text or swiping sideways no longer leaves the page. A swipe from the left edge of the screen still goes back.

### Working from afar {#v0-0-30-working-from-afar}

- When an agent takes long to start on a Mac, the conversation says that a system prompt may be waiting on that Mac's screen.
- What you sent while a start failed is kept above the message box and is sent when the conversation starts again. You can remove it first.
- Devices › Phones opens the Mac's Full Disk Access settings, so that prompts do not hold agents while you are away.

### Conversations {#v0-0-30-conversations}

- The line an agent's tools add about an image it looked at is no longer taken for a message of yours.

## 0.0.29 {#v0-0-29}

*2026-12-25*

0.0.29 redesigns the Reports page, groups conversations by project, and fixes several problems in conversations.

### Reports {#v0-0-29-reports}

- A list at the left: what needs you first, then every report under its project. At the right, the one you chose: what you asked for, the result, how it was done and what is left for you, then the whole text.
- The agent writes these lines itself as it finishes, which uses a little allowance. For earlier reports they are taken from the text.
- On a phone the list comes first, and a tap opens a report.

### Conversations {#v0-0-29-conversations}

- All conversations are grouped by project, and one started by another stands a step in under it. Both fold, and the grouping stays while you search and filter.
- Filtering by project or by machine no longer finds nothing.
- A message you send while an agent works reaches it as your own, and is no longer taken for a forged one.
- After you stop an agent and write again, your earlier messages stay in view.
- A conversation whose reply is finished no longer goes on showing that it is replying.

### Extensions {#v0-0-29-extensions}

- The two official extensions stand side by side.

## 0.0.28 {#v0-0-28}

*2026-12-24*

0.0.28 is a small update after 0.0.27.

### Attachments {#v0-0-28-attachments}

- A video you attach shows only its name and size, without an extra line under it. Videos are still sent to agents as files.

## 0.0.27 {#v0-0-27}

*2026-12-24*

0.0.27 rebuilds the whole interface, redesigns the phone and makes the quota pool steadier.

### A new interface engine {#v0-0-27-a-new-interface-engine}

- Every page on the computer and the phone runs on a new engine: long conversations are smoother, a refresh never loses your scroll position, draft or selection, and an idle window draws nothing.
- Panels open beside the button you pressed and no longer jump. Dialog buttons, quota colors and wording are the same everywhere.

### New {#v0-0-27-new}

- One New button at the top right of every page: New task, New project, Use a template.
- A new task takes a project, what to do and how: one agent, a lead with members, several versions, with an advisor, or a pipeline.

### Board {#v0-0-27-board}

- Folding or unfolding a project no longer rearranges the others or changes the zoom.
- Put projects and tasks in your own order: drag their titles, or use Move earlier and Move later.
- The needs-you mark no longer covers names, and approvals on the graph show when an action is dangerous.

### Phone {#v0-0-27-phone}

- The tabs are Overview, Board, Reports and Me. The plan is in Me.
- The Board starts with the three most urgent things that need you; tap one to answer it in a sheet and go on to the next.
- A conversation shows its full name, and what you must approve stays above the message box. Ways to send, such as Queue, are in the model and permissions line.

### Quota pool {#v0-0-27-quota-pool}

- An ended Claude sign-in on this machine no longer stops every Claude conversation.
- Signing in to another account takes effect within 15 seconds. When a sign-in ends, the conversation and the Quotas page say which account it is and how to sign in again.
- When no account in the pool can serve a request, it says why and never quietly uses the machine's own sign-in.
- Models only some accounts may use, such as Mythos, go only to those accounts.
- Claude models show their generation, and Claude Code can again be given GPT and other models.
- Claude Code conversations on the pool no longer have claude.ai connectors; use Paddock's extensions instead.

### Conversations and the Secretary {#v0-0-27-conversations-and-the-secretary}

- Compacting a very long conversation no longer hangs.
- A message shows as being worked on at once, so there is no need to send it twice.
- Several messages sent to the Secretary in a row show at once and arrive in order. Plans you tell it go straight to it.
- Renaming takes effect at once, and the computer shows what you did on the phone.
- A pasted image opens large and sharp.

### Extensions, devices and updates {#v0-0-27-extensions-devices-and-updates}

- The Extensions page is redesigned, with a switch per program for each MCP server.
- The Devices page is realigned, and online is a still green dot.
- When a new version was installed in the background, the sidebar says so and can restart into it.

## 0.0.26 {#v0-0-26}

*2026-12-23*

0.0.26 is about knowing what happened, and what needs you, without opening a conversation.

### States at a glance {#v0-0-26-states-at-a-glance}

- One set of marks in the sidebar, the board, the graph and the phone, each its own shape as well as color: a turning green ring works; an orange number waits for you; a blue dot is new and unread, and goes once you look; a red "!" stopped with an error; a grey ring was stopped half way; no mark is idle and read.
- **Idle and Stopped now mean different things**: idle has finished and waits for you, stopped was cut off in the middle. A message continues either.
- A conversation no longer stays "Running" after its reply has ended.

### Reports and the Secretary {#v0-0-26-reports-and-the-secretary}

- **Work that stops for you always has a report**: when the agent made none, its closing words are kept as one, marked Replied, never Done.
- Read a report in full and answer it on its card. Unread ones have a blue dot, and the Overview's widget shows only those.
- The Secretary no longer retells reports; it says what needs you now.

### Board {#v0-0-26-board}

- Graph: every team stays in its project, with no Stopped region; a project with nobody at work is greyed. Idle members are hidden by default (switch at the bottom left), and lines to idle agents are faint. A team of one agent is one card, open in one step.
- Timeline: a row has only its title and deadline, in one font size.
- A draft can no longer start two identical agents.

### Sidebar and Overview {#v0-0-26-sidebar-and-overview}

- The Conversations entry is gone: the project tree is the conversations. A button beside Projects opens all of them (full-text search, archived, import).
- Rows stay open or folded as you left them; member counts are gone.
- The Overview fits one screen, and the Secretary's tables and lists are drawn as such.

### Phone {#v0-0-26-phone}

- Four tabs: Overview, Board, Plan, Me. The Board's first view, Teams, has the Inbox and every conversation.
- Selecting text with a long press no longer brings up the keyboard.
- The composer's + has Camera, Photos (videos too) and Files. A video is sent as a file; agents can't watch it.

### Conversations, deliverables and extensions {#v0-0-26-conversations-deliverables-and-extensions}

- Earlier versions of a deliverable can be viewed, and pictures in a conversation follow the latest version.
- Click a thumbnail in the message box to see the picture large.
- A newly installed MCP server reaches Claude Code and Codex conversations already open, with your next message.
- No more false "Switched account" lines when a conversation and its sub-agent use different accounts.
- The browser extension works again: agents can control the tabs you add to the Paddock group.
- Messages between teams: a project's agents are found by its name, without the hints meant for agents.

### Updates {#v0-0-26-updates}

- The desktop app looks for a new version every hour. Skipping a version still updates by a small delta (in full from 0.0.27).

## 0.0.25 {#v0-0-25}

*2026-12-21*

0.0.25 makes the Secretary say less and more plainly, fixes reports that were said but could not be seen, and puts everything that waits for you on the phone into one Inbox.

### Secretary {#v0-0-25-secretary}

- **It speaks only when you are needed**: an approval, a question, an error, or news on a goal. Agents' progress messages no longer get a reply each; they go in one line the next time it speaks ("3 teams moved on: …").
- Its answer has only the parts with something in them, in the order Needs you → For you to confirm → Handled; no "none".
- No ids (and the app takes bracketed ids out of older answers); buttons instead of "click it in the app"; a tip about its settings only once.
- The Overview shows its answer as headed lines, not one run of words.

### Reports no longer folded away {#v0-0-25-reports-no-longer-folded-away}

- What an agent wrote at length in the middle of a turn (a report, findings, a list) stays visible when the turn folds; "the report is above" now points at something you can see.
- "[Paddock] Your background task … has ended" reads as "Background task "…" finished".

### Inbox {#v0-0-25-inbox}

- On the phone, Needs you and the Inbox are one **Inbox**, at the top of Conversations: approvals and the Secretary's proposals are answered in place (Allow all included), then agents' messages to you and conversations that stopped with an error.
- No Mark as read or Snooze: a row leaves once it is dealt with or its conversation is opened.
- The phone board has no Needs you view; its first view is Teams, and only Conversations carries a number.
- **An agent's message to you is in the Inbox**: until you read it, its team is under Needs you, not folded under Finished. Reports are not.

### Messages between teams {#v0-0-25-messages-between-teams}

- The team feed is one timeline of every working team; a message between teams shows in both, once.
- A message from another team is tagged (another team), without the reply hints and ids.
- A message you send to a stopped agent brings it back.
- Waiting for a message from an unknown name is an error; with several senders each message says whom to reply to; project names with "/" resolve.
- The team composer names its team, and an unknown @name is refused instead of going to the lead.

### Other {#v0-0-25-other}

- The board's status filter uses the words on the cards, with Idle added.
- On the phone the conversation header puts the state under the name, so the name shows.
- Member marks leave out the advisor; their tips match the cards.

### Upgrading {#v0-0-25-upgrading}

- One new column (a team message records its sender's team), filled in for old messages. Going back to 0.0.24 works.

## 0.0.24 {#v0-0-24}

*2026-12-21*

0.0.24 is mostly about using Paddock on the phone, and removes buttons nobody needs to press.

### Selecting and copying on the phone {#v0-0-24-selecting-and-copying-on-the-phone}

- **A long press on a reply selects text**, as in most apps: it chooses a word, the same finger moved on extends the selection, and handles at both ends adjust it before you tap the system's Copy. The conversation scrolls when you reach its edge.
- Select All in the system's menu takes that reply, not the whole conversation.
- Each message has a Copy icon under it, for the whole message.
- A long press no longer opens Paddock's menu on the phone. Edit & resend, Rewind, Fork and Split are on the computer (the hover icons and the right-click menu).

### Swipe down to close {#v0-0-24-swipe-down-to-close}

- On the phone, sheets and menus that come up from the bottom (mode, model, effort, ⋯, New conversation, Settings' dialogs…) close with a swipe down from their top; a short swipe springs back. A dialog with unsaved work stays.

### Fewer buttons {#v0-0-24-fewer-buttons}

- **Sleep happens in the background**: an idle conversation's program is stopped to save memory, and the conversation stays. It reads Idle or Done, no longer Asleep.
- Wake, Put to sleep, Sleep all idle and Close all idle are gone.
- **Every Resume button is gone too**: a stopped, failed or sleeping conversation goes on when you send it a message.
- How long before an idle agent sleeps is still in Settings.

### Clearer {#v0-0-24-clearer}

- New icons for the permission modes: a raised hand for Ask before changes, a pencil for Auto-allow edits, an open lock for Bypass (still gold). The bolt read as a fast mode.
- Claude Code's Default (recommended) names the model it runs on, e.g. "Default (recommended) · Mythos 5.2", taken from your own Claude Code settings, so the dearest model is never used unnoticed.
- A conversation's background tasks read "Background 2" (a terminal icon and the number on the phone) instead of a dot and a number that looked like an unread count.

### Routing {#v0-0-24-routing}

- In group/auto, an agent's turn (one with tools) starts at the standard tier at least. A short first message ("fix the login bug") no longer keeps the whole conversation on a small model. The light tier is for housekeeping such as titles and compaction. The routing log says "an agent's turn starts at standard".

### Secretary {#v0-0-24-secretary}

- The Secretary's 38 tools are merged into 20. It can do the same things, and the Hub still checks every limit. The tool descriptions sent with each turn are about 40% shorter.
- Triage and snooze are gone: since 0.0.23, Needs you holds only approvals and questions.
- Its quota tool describes 0.0.23's routes: Claude Code and Codex through the pool, other programs on their own login.
- A Secretary conversation already open keeps its old opening instructions until it is reset.

### Upgrading {#v0-0-24-upgrading}

- No data changes. Secretary proposals saved earlier still confirm; old triage marks are no longer read but are kept, so going back to 0.0.23 works.
- Paddock now uses our own patched build of the mygo UI library (text selection, handles, dragging); we will offer these fixes to mygo upstream.

## 0.0.23 {#v0-0-23}

*2026-12-18*

0.0.23 is a repair release: what 0.0.22 broke is fixed, and what it added that got in the way is gone. Most things work as in 0.0.21, with the quota pool kept.

### Back as before {#v0-0-23-back-as-before}

- **Claude Code and Codex go through the quota pool again**; the pool handles accounts, switching and routing. No direct route and no "Run mode" setting. Claude Code runs in its own interactive mode in the background, which saves quota; a turn that can't use it runs in Compatible mode, and the conversation says why, with Retry.
- Direct conversations from 0.0.22 move to the pool when opened and go on in the same conversation.
- **Quotas and Routing are two pages again.**
- Other programs (Copilot, Cursor, Antigravity, Gemini, Kimi, Droid…) run on the account you signed in with in them; no multiple accounts or rotation.
- Paddock doesn't change a program's settings on its own. Earlier wiring that can be undone safely is undone; anything else is shown on the Agent programs page with Restore.

### No more acceptance {#v0-0-23-no-more-acceptance}

- The acceptance bar, Accept / Send back on reports and the board's "To accept" are gone. Not happy with a result? Reply in the conversation.
- The board has three columns: Needs you / Working / Finished.
- **Reports go up one level at a time**: a teammate reports to whoever delegated to it; you get one report per task, from its lead.
- Needs you has two kinds only: approve, and answer.

### Permissions {#v0-0-23-permissions}

- Through the pool, Auto-allow edits and Bypass use Claude Code's and Codex's own modes; Auto is Paddock's local check (no quota), asking only about dangerous steps.
- Your "always reject" rules block in every mode, Bypass included (refused without asking).
- When the background Claude Code asks something itself (switch organization, move history…), Paddock never answers for you: the question and its options show as something to answer, on the computer and the phone.

### Fixed {#v0-0-23-fixed}

- Messages with images, including in the first message; screenshots are sent smaller and shown as thumbnails.
- Clean up now says what it freed; conversation logs are capped at 2 GB by default.
- The phone's tab bar in English under Chinese, and the Overview title shown twice.
- The board sometimes drawn wrong; stopped projects go to a Stopped group instead of vanishing.
- Devices: one phone no longer listed several times; revoked devices leave the list.
- Settings: the QR button can be shown again; time zones can be searched; Secretary grants have Allow.
- The first Claude Code or Codex account signed in through Paddock works at once, without a restart.

### Interface {#v0-0-23-interface}

- The computer's Overview fits one screen; the phone's home shows Needs you, Quota, Running and Plan.
- One New button on the Overview; a widget opens its page only from its title row.
- No "Start your first task" card on the Overview (onboarding has it); with no account yet, the Overview asks for one first. Empty widgets say so in the middle.
- On Windows and Linux the ☰ menu matches Paddock's look; the top bar no longer repeats the page name.
- New › Open a folder asks for the folder at once.
- Agent programs: the list on the left, one panel on the right; changes save as you make them.
- Plainer wording, e.g. "Reconnecting…" when the connection drops.

### Upgrade notes {#v0-0-23-upgrade-notes}

- No database change. 0.0.22's data stays as it was, so 0.0.22 can be installed again if needed.
- The 0.0.22 phone app still shows acceptance buttons; they do nothing and cause no error until the 0.0.23 phone app is out.

## 0.0.22 {#v0-0-22}

*2026-12-15*

0.0.22 is a big release. A new Reports page tells you what every agent did without opening a conversation. The Secretary Bot can coordinate for you. Conversations go straight to your own accounts by default and move to the next account when one runs out. Teammates' approvals go to the agent that delegated the work. The phone is much faster over the relay. Claude runs in a mode that saves allowance by default. Paddock itself is much lighter: relay messages, memory, CPU and disk all fell sharply. More programs and accounts are supported. And the code underneath had a thorough clean-up.

### Reports page {#v0-0-22-reports-page}

- **A new Reports page**, also the largest widget on the Overview. Every report, newest first: who, which task, the result (done / failed / stuck), a three-line summary, the files changed and what was delivered.
- Each card has **Accept, Send back (with a note) and Open conversation**. Items in Needs you are the same cards, answered in place.
- On the phone too.

### The Secretary Bot coordinates {#v0-0-22-the-secretary-bot-coordinates}

- The Secretary always answers in three parts: Handled / For you to confirm / Needs you, as report cards on the Reports page.
- It can propose a retry, a review, a batch, delegating work and making a team. **You confirm each one.** Dangerous operations and mode changes still need you.
- Its brief is grouped by project or team, and tells you how the last thing it handled went.
- **An API key alone turns the Secretary on.** It says roughly what it costs and offers a cheaper model.

### Direct accounts {#v0-0-22-direct-accounts}

- **Conversations go straight to your own accounts by default**, not through the pool. Programs you set to use the pool stay that way.
- **Automatic account choice** among one vendor's accounts, with Use first / Normal / Use last and Pin one. When an account runs out, the conversation moves to the next at the end of the turn and goes on, with a line saying so. With all used up it waits until one is back and then goes on by itself.
- This machine's own sign-in is a row in the list. Usage comes from the vendor; when that cannot be read, from what the program reports.
- The conversation header shows its account. The model picker has two groups, Own (direct) and Other vendors (via gateway); switching to another vendor's model mid-way carries on the same conversation.
- Quotas and Routing are one page, Quotas: accounts and usage, how accounts are chosen, borrowing across vendors, and where requests go (direct conversations drawn too).

### Approvals and modes {#v0-0-22-approvals-and-modes}

- **Four modes**: Ask every step, Auto-allow edits, Auto, Bypass. Plan is a switch; turning it off goes back to the mode before. Claude Code and Codex use their own modes when direct, and Paddock follows when the program changes mode itself.
- **A teammate's approval goes to the agent that delegated the work.** It reaches you only when that agent passes it up, is stuck itself, or the request is above its own mode. A new block, "Approvals agents are handling", shows who handles each and where it runs; you can step in.
- One approval queue. Every count (tray, phone, push, Overview, board) counts only what is yours.
- Allow all approves ordinary permission requests only, never mode changes, questions or rules.
- A mode request with no time now reads "until the task ends", not "0 min".

### A faster phone {#v0-0-22-a-faster-phone}

- Over the relay: nothing is sent again when nothing changed, only the difference when something did; data is compressed; the token is renewed before it expires.
- The phone stops pulling in the background, and opens on what it had.
- "Today's relay allowance is used up" now says what really happens, and when it resets.

### Board {#v0-0-22-board}

- No project goes missing: sleeping agents show as "N asleep hidden", one click away; agents are placed in their project by their folder, and the rest go under Unsorted.
- A handoff's history no longer folds away the agent who took over.
- A new task can have a deadline, shown in the Plan.

### Sub-agent conversations {#v0-0-22-sub-agent-conversations}

- Open a sub-agent to see its own whole conversation, read-only and live, on the desktop and the phone.

### Devices page {#v0-0-22-devices-page}

- Pairing a phone, joining a Hub, the relay and borrowing a pool on the local network are all on the Devices page.
- A device that is not the Hub shows things right: storage says "on <Hub name>", `~` is the Hub machine's home, and a phone no longer says "This Mac".

### Teams grow with the work {#v0-0-22-teams-grow-with-the-work}

- Teams have no fixed shape. An agent offers Make more versions and Add an advisor; a single agent that delegates for the first time gets a team.
- **Templates** in the New menu: four built in, your own, and ones shared with you. Save a team as a template (no keys, no Bypass).
- Agents can **message across teams** (find one by id or project/name; the message says which team it came from; each project can turn it off). Delegating and approving across teams are not allowed.

### Chrome extension {#v0-0-22-chrome-extension}

- The extension is ready for the Chrome Web Store (install it from there once it is listed). A store copy pairs once: in Paddock, Extensions › Browser, click Pair, and enter the code in the extension's popup. Loading the folder still works.

### Storage limits {#v0-0-22-storage-limits}

- Conversation logs, attachments and logs have limits and are cleaned up: a deleted conversation's log goes with it, finished ones by age and size; attachments nothing uses are reclaimed; logs rotate past 5 MB; forgotten Hubs and remote caches older than 30 days are removed.
- The Storage page in Settings has two parts: On the Hub and On this device.

### Claude: Save mode and Compatible mode {#v0-0-22-claude-save-mode-and-compatible-mode}
- **Subscription accounts run Claude Code in Save mode by default**: its real interactive mode, in the background. Public measurements show the headless mode (`-p`) can use a plan's allowance 1.5–2.9× faster. Approvals, the four modes and plan, Stop, steering, sub-agents and resuming all work; replies arrive a paragraph at a time.
- **Compatible mode** streams word by word, and gains rewind and fork, steering that moves running work aside first, and catching up on runs that ended while Paddock was closed. API keys and gateway conversations always use it. If Save mode can't start, that turn runs in Compatible mode and the conversation says why.
- Choose in Agent programs › Claude Code › Run mode: By account type (default) / Save / Compatible.

### Lighter and cheaper to run {#v0-0-22-lighter-and-cheaper-to-run}
- **Relay**: changes are pushed only when they happen, live text only for the conversation on screen, the phone hands over to push 30 s after going to the background, and a direct route is used whenever there is one. An idle hour in front: 139 messages → 12; phone in the background 7 → 1; a minute of streaming 97 → about 40. LAN traffic fell more than twentyfold too.
- **Memory**: the Hub's start on real data peaks at about 50 MB instead of about 400 MB; opening a long conversation no longer spikes.
- **CPU**: an idle Hub barely wakes; the phone draws only the tab on screen (streaming: 12% → about 2%); animations run slower and stop with Reduce Motion; usage is read often only while someone looks.
- **Processes**: every idle agent's process stops (the next message resumes it); the Chrome Paddock starts closes after 10 idle minutes.
- **Disk**: the Mac app 71 MB → 48 MB; finished conversation logs are compressed; account folders no longer keep their own copies; the database is smaller. A 2.1 GB data folder measured about 0.75 GB after.
- Search is faster and also finds words in tool output.

### More programs and accounts {#v0-0-22-more-programs-and-accounts}
- New as conversations: Droid, Qoder CLI China, Devin, Kilo, MiMo, Oh My Pi, Grok. Programs whose approvals are untested show "Unverified".
- 20 programs, including Copilot, Kimi, Gemini and Cursor, can keep several accounts; new conversations take them in turn and move on when one runs out.
- A program too old to run says which version to update to; questions a program asks go to Needs you.

### Command line {#v0-0-22-command-line}
- A bare `paddock` prints help and starts nothing. Commands are grouped as Hub / Work / Setup, in the app's words (`quotas`, `conversations`, `devices`, `doctor`…). Old names still work, print their new name, and go in 0.0.24.
- New: `paddock hub start | stop | status`, and `paddock team send | report | delegate` for programs without MCP.

### Structural clean-up {#v0-0-22-structural-clean-up}

The Hub is put together in one place; Claude Code and Codex run only through Paddock's own drivers; there is one record of a conversation, folded on the Hub and sent to the app ready to show; the app reads the Hub's snapshot only; and one idea has one word. You will not see this directly, but changes come faster and break less.

### Upgrade notes {#v0-0-22-upgrade-notes}

- **Existing Claude Code and Codex conversations move from the ACP adapters to Paddock's own drivers.** They resume the same conversation by themselves; nothing to do. `claude-agent-acp` and `codex-acp` are no longer needed.
- **Account folders' conversation history is linked to the program's own folder**, so a conversation goes on after a switch. What an account folder held there is kept, renamed `*.before-share`, never deleted.
- **Teams have no mode any more.** Mode and Auto-approve are gone from team settings, and old values are cleared on upgrade. A mode belongs to a conversation; a new teammate copies its delegator's.
- **Teammates' approvals go to the delegating agent first**, and no longer appear in your Needs you unless it passes them up.
- **The new app needs a Hub of 0.0.16 or later.** An older Hub is told to update.
- **`paddock hub start`** (the old `paddock hub --all` still works) runs the whole Hub in one process (gateway and agentd too).
- **Nodes now dial in on port 3538** (it was 3537). A node joined by hand with 3537 written in needs 3538.
- **The first start takes a few seconds longer**: the database upgrade and tidy-up (about 7 s on real data), then normal. Old conversation logs are compressed after a quiet hour.
- **Command line renames**: scripts using `paddock accounts` need `--json` for the old output; `paddock warmup` (now `quotas warmup`) needs `--yes`; `paddock pair` fails without a running Hub instead of starting one.
- **Adding a machine of the same kind over SSH** now downloads the CLI once from the release (the app no longer carries a copy).

## 0.0.21 {#v0-0-21}

*2026-12-14*

0.0.21 makes the first run easier, lets the Secretary Bot chat right on the Overview, asks you less about teammates' approvals, and fills in the browser extension, usage and plans.

### Overview and first run {#v0-0-21-overview}

- **The Secretary Bot chats in place on the Overview.** Sending no longer jumps away. The reply shows in the widget, which scrolls. The line takes attachments and pasted images, with New project and New task beside it.
- **A new default layout.** The Secretary is on the left, three rows tall. Needs you, Organization and Running are in the middle. Quota, Where requests go and Plan are on the right. Rows stretch to the window. A layout you arranged stays as it is; only Reset to default uses the new one.
- **You can start with no project.** The project field offers "Open a folder…" and "New empty folder…" right there. With no project, the project rows come first in the menu.
- **Solo, Lead + team and Pipeline are in plain view**, and the menu has a Pipeline row.
- **The welcome has one more step, "Start your first task":** pick a program and a project, and write a first line. With no conversations, the Overview shows the same start card.
- **Open a folder starts on the folder browser,** with a breadcrumb and a path line.

### Conversations and teams {#v0-0-21-teams}

- **A teammate starts in the mode of whoever delegated it,** and always gets its own worktree. Approving a plan now starts the work instead of leaving it in read-only planning.
- **Approvals go to the delegator first,** up the chain. Only what the lead cannot answer reaches you. "Show it" on the approval bar now opens the request.
- **The review bar:** "Waiting for your review · N files changed", with View changes, Accept and Send back (with a line if you like).
- A reply that ends a turn is no longer folded into "Worked for N s". Tool calls in old records that stayed "running" are closed.

### Plans {#v0-0-21-plans}

- **Plans that are due start by themselves.** A plan or rule can go to an existing agent and wakes it if needed.
- **The Secretary can propose creating, changing and deleting plans.** You confirm each one.
- **New "My time zone"** in Settings. New rules and the Secretary's proposals use it.

### Secretary Bot {#v0-0-21-secretary}

- It sees every project, including those with no conversations. Archived ones no longer crowd the Overview.
- Choosing its model works like a new conversation, with a thinking effort.
- When it is off, its page says how to turn it on.

### Quotas, Routing and usage {#v0-0-21-usage}

- We checked caching and usage counting item by item: tool search, cache marks, cancelled requests billed, and more. On a long conversation the cache hit is about 96.5%, with no resends.
- "Use first / Use last" on Quotas takes effect at once.
- Routing's "Recent requests" is a block with its own scroll: 50 rows, then Show more.
- A Hub update says "Paddock is restarting (the computer is not)".

### Browser {#v0-0-21-browser}

- **The extension connects again,** with a 3-step install guide and a zip.
- **A new popup and in-page overlay,** light and dark, with real states. The icons are the Paddock mark.
- **A Chrome side panel:** see conversations, send a message, stop, or start a new one in a project, without leaving the browser.
- Official extensions is the first tab on the Extensions page.
- For now you install the extension by loading its folder (the 3-step guide). It is not on the Chrome Web Store yet.

### Phone {#v0-0-21-phone}

- The Settings title has no faint double. The collapsed title bar no longer shows content through it.

## 0.0.20 {#v0-0-20}

*2026-12-14*

0.0.20 is the redesign: a new sidebar and a widget Overview, a tidier conversation page, a Plan page, Quotas and Routing as two pages, a real phone layout, worktrees managed like Orca's, a gateway checked against magpie, and conversations that open at once.

### Pages {#v0-0-20-pages}

- **Sidebar** in two groups, Work and Resources, with the Secretary Bot pinned on top (off by default; it needs a subscription to turn on).
- **Overview** is a grid of widgets you can move, resize, add and remove; a click on a widget opens its page.
- **Conversation page:** a quieter header (program · model · machine · context), the ⋯ menu in groups (Conversation, Team, End, More), "Compact now" only past 80 %, the composer fixed at the bottom, split columns level with each other.
- **One "＋ New" menu** everywhere replaces the old new-task page; More options holds branch, attachments, goal, reviewer and advisor, lead + workers, pipelines and templates.
- **Plan:** calendar and rules on one page, edited in a side drawer.
- **Quotas and Routing** are separate pages. A group can move on when allowance falls below a level or after errors in a row, say whom it serves by default, pick the cheapest, and name model + account candidates.
- **Team board:** the same cards everywhere; the right panel is Approvals and Team messages.
- One image viewer with previous/next, thumbnails and zoom. Small print that only repeated a title is gone; explanations are behind ⓘ.

### Phone {#v0-0-20-phone}

- Five tabs: Overview, Board, Conversations, Plan, Me. The Overview only shows; the Secretary Bot widget shows its last reply.
- Every menu opens as a bottom sheet; ⓘ can be tapped.

### Worktrees and teams {#v0-0-20-worktrees}

- **Archive** a conversation's worktree (the branch and the conversation stay, opening it rebuilds the folder), **delete** it (asks first when commits would be lost) or **pin** it.
- **Clean-up by rules**, not timers: only "teammate done and merged" is on by default; "merged", "unchanged for a day" and "inactive for 30 days" are opt-in. Nothing goes while its agent or terminal runs, with uncommitted or unmerged work, ignored files only it has, another conversation inside, or pinned. Settings › Worktrees shows a preview and the last runs.
- `.worktreeinclude` copies files like `.env` into new worktrees; a project can run a setup command.
- Branches are named after the task. Versions of one task can be compared and one kept.
- A project's Worktrees sheet lists every worktree, Claude Code's included.

### Fixes {#v0-0-20-fixes}

- Conversations open at their latest messages instead of filling in from the first; reopening one is instant.
- Steps of a sub-agent workflow no longer stay "running" forever; they fold under their Workflow card.
- Gateway, checked against magpie: an out-of-credit account rests 30 minutes, millisecond reset headers are read right, compactions route like the conversation, an import naming unknown accounts drops them instead of failing.
- Claude runs keep their cache: the bridge no longer restarts a run on system notes, keeps the first working folder and keeps idle runs 55 minutes.
- Teammates' approvals go to the agent that delegated first; unread messages no longer show as "to review".

## 0.0.19 {#v0-0-19}

*2026-12-13*

0.0.19 fixes 0.0.18: conversations that vanished from projects, conversations that could not restart after their folder was cleaned up, a busy CPU, and the team board's "＋ New" opening the old full page.

### Fixes {#v0-0-19-fixes}

- **Conversations no longer vanish.** A project's conversations were hidden whenever one of its cleaned-up worktrees was gone and nothing in it was running. Now a conversation is hidden only when its project folder itself is gone.
- **Clean-up no longer removes a conversation's folder right after it stops.** Over the limit of sleeping worktrees, clean-up took the newest ones, including your own lead conversations a minute after they stopped. It now never takes a conversation you started, and takes a teammate's only after six hours asleep with nothing unsaved.
- **A conversation whose folder was removed starts again.** Restarting it makes the worktree again from its branch or last checkpoint, instead of failing with "npx was not found".
- **Much less CPU.** The Hub keeps the conversation index in memory and reads it again only when it changes; bursts of refreshes in the app fold into one.
- **"＋ New" on the team board always opens the small menu**, also on an empty or all-asleep board, in the timeline and in columns; a draft made from it shows at once.

## 0.0.18 {#v0-0-18}

*2026-12-12*

0.0.18 is a clean-up release: a clearer sidebar and a composable Overview, a tidier conversation page, the old start-agent sheet retired, and fixes for the advisor, the message queue, goals, sub-agents and the phone.

### Sidebar, Overview and pages {#v0-0-18-pages}

- **Sidebar in a fixed order you can change.** Overview, Team board, Conversations, Schedule, Deliverables, Quotas & Routing, Extensions; Rules, Devices and Agent programs sit in a collapsible "⋯ More". Drag any entry in or out of More.
- **Overview made of widgets.** Pick and arrange quota, running and planned tasks, the agents' organisation, projects, timeline, board and a small routing tree; three presets; the Secretary Bot can take a whole column. The phone uses the same layout.
- **Quota shows the 5-hour and weekly windows together**, with one set of status colours everywhere.
- **Settings is a directory of categories** instead of buttons along the top. The Browser is an official extension under Extensions. Rules are edited as one sentence; old rules still load.
- **Team board:** adding works with no projects, the timeline fits its range by itself, each card says its task, and an agent opens the same way from anywhere.

### Conversations {#v0-0-18-conversations}

- **One start page.** Every "＋" and "Add an agent…" opens New task under that agent; the old start-agent sheet is gone.
- **The queue holds only what you typed.** The advisor's answers, teammates' messages, a goal's rounds and its "/goal clear" go to the agent in order and show as a folded card naming their source.
- **Sub-agents open from the board, the conversation and ⌘K**, ended ones included, and no longer stay "running" after they finish.
- **Goals no longer stay "running" for ever** when a background task never reports its end; "Review and goal" shows for every program.
- **Select text** on any reply (and in a side question) opens it where a finger can select any part.
- The composer row never overlaps on narrow widths: lower-priority pickers fold into ⋯, Stop and Send/Queue always stay.
- A conversation list row names its project once.

### Phone {#v0-0-18-phone}

- On iPhone a swipe back only works from the left edge, so selecting text no longer leaves the page.
- A stale "Board" large title is no longer drawn over a conversation after switching back and forth.

## 0.0.17 {#v0-0-17}

*2026-12-11*

0.0.17 adds an everyday Chrome MV3 tab-group extension with transparent CDP bridging, session context and prompt-cache analytics, gentle expiring-quota reminders, read-only external provider config import, General Bot confirmation cards, workflow shortcuts, Windows Job Object process-tree cleanup, and Hub-wide idle agent memory caps.

### Everyday Chrome extension and Playwright CDP bridge {#v0-0-17-browser-extension}

- **Chrome MV3 extension with blue `Paddock` tab-group isolation.** Reuse your everyday Chrome logins while strictly isolating agent visibility and `chrome.debugger` access to tabs inside the dedicated blue `Paddock` tab group—tabs outside the group remain invisible and untouchable.
- **On-demand overlay, instant Stop, and keepalive.** The Shadow DOM control border, click ripples, and in-page Stop button inject on-demand only into grouped tabs (never touching other sites); clicking Stop detaches all debuggers and turns the group grey (`Paddock (Stopped)`), while `chrome.alarms` keeps the service worker reconnecting across Hub restarts.
- **Loopback transparent CDP bridge and one-click install.** A loopback-only bridge (`127.0.0.1`, constant-time 32-byte pairing token + `chrome-extension://` Origin validation) speaks full Playwright `connectOverCDP` target auto-attach (`Target.setAutoAttach`, `setDiscoverTargets`, `getBrowserContexts`, `createTarget`, `closeTarget`). Switch between Dedicated Chrome and Everyday Chrome in Browser settings and launch `chrome://extensions` with the unpacked folder revealed and copied.

### Cache observability, expiring quota nudges, and config import {#v0-0-17-quota-cache-import}

- **Session context & Prompt Cache breakdown.** Expand the collapsible “Context & cache” card in the session Changes sidebar to inspect context window fill, cache hit rate, cached vs. fresh input tokens, output tokens, and estimated share across tools, replies, prompts, thinking, and attachments—with a gentle compaction hint when tool output exceeds 50%.
- **Idle expiring quota reminder on Overview.** When the gateway flags an account with expiring unused quota (`IdleExpiring`), Overview displays a dismissible banner with remaining percentage, calendar-aware reset time, and one-click jumps to Schedule or New task.
- **Read-only external provider config import.** Scan CC Switch, `~/.claude/settings.json`, and `~/.codex/{config.toml,auth.json}` without ever modifying source files (symlink-safe write guard, masked key hints, automatic localhost/loopback filtering) and atomically merge only selected providers from Quotas & Routing › “Import from tools…”.

### Workflow closures, process/memory governance, and polish {#v0-0-17-workflows-and-governance}

- **General Bot structured confirmation cards.** Natural-language schedule and recurring-rule prompts in Overview’s General Bot bar pop an inline confirmation card (editable title, parsed deadline or cron, project selector, Escape to cancel, or “Send to Bot instead”) before creating Events or Automatic rules.
- **Automate-after, fresh-session rewind, and cross-node auto-merge.** Graph card menus add “Automate after…” pre-filling `WhenDone` in Rules; checkpoint restore preview adds an optional “Also start a fresh session (clear agent context)” checkbox (`how="fresh"` zero-history handoff); cross-node `autoMerge` fetches remote `paddock/*` branches safely before merging.
- **Windows process-tree cleanup and Hub memory governance.** Windows Job Objects (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`, with hidden `taskkill /T /F` fallback) prevent orphaned grandchild processes across ACP, ConPTY, and Claude CLI; headless Hub daemons default to `GOGC=50` + `1 GiB` soft `GOMEMLIMIT`; Hub-wide `max_idle_alive` (default 4) LRU-sleeps excess idle workers automatically.
- **Full-codebase reliability, streaming, and mobile fixes.** Fixed long mobile PDF/media deliverable streams aborting at the 10–15s RPC timeout, eliminated single-node synthetic `LastSeen` hash churn to restore idle polling backoff, fixed source-switch watcher leaks and stale refresh overwrites, serialized `gateway.json` writes across imports and edits, closed handoff/PTY/Hub-shutdown concurrency races, allowed paired full devices to toggle `PUT /paddock/accounts/own`, enforced Stop on `Target.closeTarget`/`activateTarget`, made the iOS push notification extension optional when its profile secret is absent, synced the desktop View menu, wrapped narrow phone rows cleanly, and pruned dead helpers and shadowed translations.

## 0.0.16 {#v0-0-16}

*2026-12-11*

0.0.16 strengthens Paddock’s foundation with a refactored UI state and Hub architecture, introduces a cache-preserving quota routing brain, unifies everything that needs your decision into one Attention queue, merges Subscriptions into Quotas & Routing, adds safe rewind previews, diff annotations, revocable external share links, triage-first Overview & weekly Schedule, browser control overlays, and mobile polish.

### Routing, prompt cache, and quota brain {#v0-0-16-routing-and-quota}

- **Strong prompt-cache stickiness.** Automatic groups lock a session to its turn-1 `(provider, model, account)` instead of mid-conversation ranking switches, falling over only on exhaustion or errors while splitting stateless background tasks (compaction, titles, summaries) to light models.
- **Harness affinity and scarce-model isolation.** Codex defaults to Codex native models (`sol`), Claude Code to Claude (`sonnet`/`opus`), and Antigravity to Gemini (`neon`) with cross-vendor borrowing behind explicit fallback; scarce top-tier models (`fable`/`mythos`/`astra`) are isolated from automatic default selection unless explicitly opted in.
- **Four-tier cost ladder and weekly protection.** Accounts are prioritized by expiring subscriptions (with strict degradation when exact reset timestamps are unavailable), off-peak discounts and regular plans, pay-as-you-go/overflow credits, and local models, with an 85% long-window guard and spread-load threshold of 2 active sessions.
- **Subscriptions merged into Quotas & Routing.** Manage accounts directly from the right column of the Routing flow graph (with cost tier badges, un-dimmed idle accounts, and live first-hop route previews), 4 unified strategies, guardrail switches, and seamless `/quotas` compatibility.

### Unified Attention, Overview, and Schedule {#v0-0-16-overview-and-schedule}

- **Single “Needs you” (`Attention`) triage queue.** The Hub generates one deduplicated list of the four boss-decision classes (approvals, blocked/missing materials, deadline risks, and review/reply), shared by the sidebar badge, Board, Graph cards, Overview, and phone tab badge.
- **Triage-first Overview (`/home`) and Weekly Schedule (`/schedule`).** Opt in via Settings › “Use Overview as home page” (default off) for a unified General Bot bar, pinned Needs you + Today column, customizable widgets (no drag-and-drop), project `.paddock/MEMORY.md` viewer/editor, and bottom quota/bots/machines status bar. Schedule displays deadline-backed Events alongside scheduled rules with full CRUD and quota-aware `internal/planner` risk alerts.
- **Cleaner sidebar, global sleep safety valve, and Graph focus.** The sidebar consolidates to 7 destinations (Overview, Schedule, Conversations, Team board, Deliverables, Quotas & Routing, Extensions; Rules, Devices, Agent programs, and Browser in Settings). Sleeping agents hide by default on the Graph (one click in Layout › Show asleep to reveal), and a unified “Sleep all idle” safety valve is available from the Overview bar, Command Palette (`⌘K`), and Settings › Teams.

### Review safety, sharing, browser control, and mobile {#v0-0-16-review-browser-mobile}

- **Checkpoint rewind preview and line-by-line diff annotations.** Restoring a checkpoint previews affected files, `+added/−deleted` counts, and a read-only patch before touching files. Add, edit, and delete line-level notes on session and deliverable diffs and send them in a single message.
- **Revocable external deliverable share links.** Share deliverables through the relay with configurable expiry, optional salted passcode, copy-link, and instant revocation, plus assign deliverables to scheduled Events.
- **Controlled-page browser overlay and Stop button.** Agent-driven tabs display a Shadow DOM control border, click ripples, an in-page and in-app Stop/Resume switch that immediately blocks further MCP tool calls across processes, and an opt-in natural pacing toggle.
- **Mobile polish and foundation refactoring.** Authenticated loopback decrypting proxy enables native phone PDF and media WebViews over E2EE Hubs; QR scanning auto-refreshes when returning from camera settings; phone/Android onboarding supports pasting pairing links; empty online boards show guided actions; phone titles collapse on scroll. Unified `nui.DecodePicture` fixes inline conversation SVGs, page state moves onto App-scoped containers with CI guardrails, and Hub/agentd services are cleanly modularized.

## 0.0.15 {#v0-0-15}

*2026-12-11*

0.0.15 focuses on rock-solid controls, cleaner deliverables and media playback, self-cleaning worktrees, unified agent routing, and recovery when an agent disconnects or hits its limit.

### Controls, Graph, and mobile {#v0-0-15-controls-and-mobile}

- **Stable typing and switches.** A unified form sync primitive (`FormSync`) resets debounce on the last keystroke, pauses during IME composition, and never overwrites local edits with stale snapshots while saving. Graph draft editing, settings, and rules no longer bounce switches or scramble Chinese input.
- **Graph layout, one ＋ New button, folder picker, and custom templates.** Re-layout anchors the selected card instead of jumping away, and tree headings clear moved cards. The toolbar keeps one blue ＋ New button, a shared native/remote folder picker replaces manual path typing, and teams or drafts can be saved, edited, and reused as custom templates.
- **Clearer quota reset times.** Reset times format by local calendar day across the app: today shows the time, overnight and within 7 days include the weekday (e.g. “Sat 03:00”), and tooltips show the full date and time.
- **iPhone fixes.** “Close all idle” uses a full finger-high row and always reports how many closed, none available, or why it failed (with the toast above the tab bar). Board content no longer scrolls through the title. Composer pills no longer overlap when Queue appears—overflowing pills fold into the `…` menu.
- **Other UI fixes.** Right-panel tabs keep their labels, queued messages no longer show “Sending…” at the same time, and optional free-text answers on question cards can be submitted empty.

### Sub-agents, routing, and recovery {#v0-0-15-agents-and-routing}

- **Sub-agent rules in one place.** Paddock recognizes Antigravity’s `invoke_subagent` and `swarm` additions as well as asynchronous launches. Replaying a parent conversation never resurrects finished sub-agents as running, and all ended sub-agents (including errored ones) fold cleanly into “+N finished” on the Graph.
- **Unified agent capability table and Antigravity gateway.** Program capabilities, session-scoped launch isolation (`SessionLaunch`), and `agy`/`antigravity` IDs are unified in one table. Antigravity routes through the gateway’s Gemini endpoint, Claude Code / Codex / Antigravity pass the approval matrix, and untested programs are labeled Experimental.
- **Disconnected and rate-limited sessions stay recoverable.** Crashed processes and stream-level 429 quota limits stay in place with their reason, persisted resume handles, and clear resume or handoff actions.
- **Program fixes.** Sending a message no longer pauses an active Goal; Factory Droid sign-in prompts finish cleanly instead of hanging; config-wired and roster delegations record the actual model run; Qwen disables unused background memory/suggestion calls; Copilot no longer records cumulative usage on cancelled turns.

### Deliverables, worktrees, and relay {#v0-0-15-deliverables-and-hub}

- **Deliverables noise reduction and media playback.** Only write/edit/generate tools auto-record files (read tools never trigger deliverables), auto-detected files stay out of conversation chat and Graph cards, and workspace polling caches missing-file checks. Video and audio deliverables stream with HTTP Range support (WebView player on desktop, stream-to-temp system open on mobile), and non-UTF-8 binaries never render as garbled text.
- **File-path links open files, never a dead page.** Clicking absolute paths or `file://` links opens matching deliverables or reveals/copies the file instead of landing on a placeholder page. Unknown routes now show “No such page” with a back button.
- **Self-cleaning worktrees, Claude resume, and live relay updates.** Read-only roles skip worktrees; cleanly merged member worktrees and branches are deleted once exited; empty branches expire after 1h and merged leads after 24h, with daily orphan sweeps. Claude bridge suspends idle runs and resumes with `--resume`. Devices follow Hub relay changes automatically, with a 14-day old-relay redirect and LAN fallback for offline phones.
- **Mobile encrypted notifications and client API cleanup.** Mobile push notifications decrypt event details with localized fallback on iOS extension timeout. The client layer consolidates 65 small interfaces into 7 domain APIs and removes 6 unused legacy HTTP routes.

## 0.0.14 {#v0-0-14}

0.0.14 adds more ways to set up and manage agents on the Graph, follow work on the Board, and keep the Hub tidy.

### Graph and Board {#v0-0-14-graph-and-board}

- **One ＋ New menu.** Start a conversation, add a blank Agent, pick a template, or open a folder, create an empty folder, or clone a repository for a new project. Set up draft agents and their roles before launching them.
- **A side card for each agent.** Click an agent to see what it is doing, its last report and deliverables. Approve or reject a request, or send it a line. The close menu lets you stop this turn, put the agent to sleep, archive it, or delete it.
- **See what needs you.** The Graph has needs-you bubbles, a legend, keyboard shortcuts and ⌘Z undo. Background tasks appear under their agent. Tree headings show the agent name without a clock time.
- **Follow tasks on the Board.** Columns group tasks into Needs you, In progress, To accept and Finished. The timeline shows when agents were working, waiting for you, idle or asleep.

### Hub and connections {#v0-0-14-hub-and-connections}

- **Housekeeping switches.** The Hub can merge a finished member’s clean branch into its lead’s branch without merging into main. It can also clean up merged worktrees. Logs rotate, old temporary files are cleaned up, and Settings › Storage has a Clean up now button.
- **Fewer relay requests.** Devices switch to a direct LAN connection when possible. The relay batches frames, and remote workspaces poll more slowly over it.

### Conversations and subscriptions {#v0-0-14-conversations-and-subscriptions}

- **Smoother conversations.** Typing is faster and the app uses less memory. A sent message stays visible, and sending to an idle agent skips the queue. While waiting for a reply, the conversation shows elapsed time such as “Thinking… · 12 s”.
- **Files and panels.** Drag files from Finder anywhere over a conversation to attach them, or drop them over the Board’s team messages. Open HTML deliverables in the app. Close the side panel with its close button, Esc or ⌘W.
- **Background work.** Active background tasks keep their agents alive. When the last task finishes, an idle agent is notified. The Hub clears stale running states for background sub-agents.
- **New tasks and import.** The prompt is optional for Single agent, Executor + advisor, and Lead + workers. Conversation import runs in batches and shows progress.
- **Routing and sign-in.** One button switches Routing between 5-hour and weekly limits. Narrow subscription cards show reset times. Codex credit balances show in Subscriptions, Routing identifies accounts using credits, and Claude accounts that need attention offer Sign in again.
- **Other fixes.** Windows child processes no longer flash CMD windows. Clearer errors explain when no model is served or an agent fails to start. The CLI validates missing inputs and reports unavailable agents. Direct usage is priced when the agent supplies token counts without a cost.

## 0.0.13 {#v0-0-13}

*2026-12-10*

0.0.13 is a bug-fix release: subscriptions, conversations across machines, sub-agents, and a few smaller fixes in the conversation, the board and New task.

### Subscriptions and routing {#v0-0-13-subscriptions-and-routing}

- **Unused Claude accounts recover by themselves.** A Claude account left unused for a while showed Error ("the Claude sign-in has expired") until a turn happened to run on it. Paddock now has Claude Code renew the sign-in by running `/usage` in that account's folder. This asks no model and uses no quota. Paddock then reads the usage again.
- **5-hour or weekly quota in Routing.** A switch beside the time range picks which window the flow's accounts show. It defaults to 5 hours, the one that usually runs out first. An account with any window used up still shows Used up.

### Conversations {#v0-0-13-conversations}

- **Conversations started on another machine open at once.** Opening a conversation made on another machine before this one's list caught up said Not found, and kept saying it until Paddock restarted. The list is now read again before saying so, and a page that failed is tried again with each new list.
- **Sub-agents sent to the background.** Their card showed Done with "Async agent launched" as soon as they started, and their end was a separate line of the conversation. The card now stays Running until the sub-agent ends, then shows its summary as the final message.
- **A failed command no longer splits a run of steps.** A command that failed (for example a grep that matched nothing) broke a folded run in two with a card between. It now folds with the others, and the run's line says how many failed, in red.

### Teams, board and New task {#v0-0-13-teams-board-and-new-task}

- **Names in your language.** A new team's lead is named 主控 in Chinese and lead in English. A worker waiting for its name is 工作 Agent N or Worker N. Names show as they are kept, with no translation on top.
- **Board titles match the sidebar.** A task with no title of its own showed the project's name over every tree. Each tree now shows the team's name as the sidebar does, so renaming the lead renames it.
- **New task.** The Title field is gone: a task is named after its prompt. Turning on Add an advisor no longer turns on Add a review with it. Executor + advisor still reviews by default.

## 0.0.12 {#v0-0-12}

*2026-12-10*

0.0.12 tightens the sidebar, routing and quota displays, deliverables, member lifecycle, and gateway context/compaction handling.

### Sidebar and Secretary Bot {#v0-0-12-sidebar-and-secretary-bot}

- **Fixed section headers.** The Projects and Machines headings stay put while their lists scroll independently. When the project list is short, Machines follows closely below it; collapsing Projects frees that space for Machines.
- **Cleaner tree guides and selection.** Indent guides stay gray across expanded, hovered, and selected rows, with horizontal branches for visible children and vertical lines ending at the last child. Hover and selection highlights stay inside the row while keeping indented areas clickable.
- **Project filter and sizing.** The project filter is a search glass beside `＋` that expands on click. Project rows use the full width and folder labels match the Projects heading size.
- **Secretary Bot entry and board sidebar.** The desktop tab now shows its icon with "Secretary". Sending a message from the team board's Secretary sidebar keeps you on the board, prevents duplicate submissions, and restores your draft if sending fails.

### Routing, quotas, and deliverables {#v0-0-12-routing-quotas-and-deliverables}

- **Automatic tier model picker.** Light, Standard, and Heavy tiers show a single Automatic option plus searchable concrete models grouped by provider (falling back to automatic rankings if the catalog is empty). The picker popup clears the other tier rows, and saving/canceling or clearing the last override restores defaults.
- **Consistent remaining quotas.** Quota displays read as remaining percentages everywhere. Routing shows the tightest quota window with its scope ("5h" or "Week"), and Routing, Subscriptions, and the board apply the same expiration rule once a reset passes.
- **No automatic diff deliverables.** Finished turns no longer generate automatic code-diff deliverables, and legacy automatic diffs are hidden from the Deliverables list, counts, and conversation history. Markdown files, explicitly shared patches, reviews, and checkpoints remain available.

### Team members and gateway {#v0-0-12-team-members-and-gateway}

- **Member recycling and dismiss.** Default one-shot delegates go to sleep after their accepted done report finishes its turn, keeping their conversation, branch, and worktree. Reassigning wakes them back up, and long-lived delegates can still be requested. Leads can dismiss members they delegated, and the board and sidebar offer Dismiss and Close all idle.
- **Claude context accounting.** The Claude bridge now reports each request's own input and cache counts instead of accumulating earlier omitted requests, preventing inflated context meters and premature compaction. Aggregate billing continues to be tracked separately.
- **Codex routed compaction.** When Codex runs through `group/auto` or non-OpenAI routes, the gateway now returns a Codex-compatible compaction checkpoint instead of a plain reply.
- **No post-usage failover replay.** Once an upstream provider reports positive token usage on a stream that fails before content, the gateway records and returns that failure instead of replaying the whole prompt on another account. Pre-usage failover still works.
- **Buttons and icons.** Fixed missing icons on Add a review and recurring board tasks, and aligned hover hit geometry across shared buttons and side-question actions.

## 0.0.11 {#v0-0-11}

*2026-12-09*

0.0.11 fixes things found while using 0.0.10 every day.

### Two things change when you update {#v0-0-11-two-things-change-when-you-update}

- **Finished turns fold.** A turn that is over shows your message, one line ("Worked for 4 min · 32 steps ›") and the answer. Click the line to open the steps. A failed or running turn stays open.
- **Bypass means bypass.** Under Bypass nothing asks, not even for risky commands. Rules you wrote to refuse something still refuse, and an agent's own questions still come to you. If you want a safety net, choose the new **Auto** mode: only risky steps ask (for Claude Code, its own auto mode decides).

### Faster and lighter {#v0-0-11-faster-and-lighter}

- **Much less CPU.** The app held its memory under a fixed 64 MB limit while the Hub ran inside it, so Go's cleanup ran without a pause (230–470% CPU). The limit is gone on the desktop.
- Replies show as they stream; a side question shows at once with "Answering…".
- Pictures in a conversation are kept up to 96 MB, and a conversation not looked at for 10 minutes lets go of its caches.

### Approvals {#v0-0-11-approvals}

- **One press is enough.** An answered card stays away until the Hub has answered; it came back for a moment, so one press looked lost.
- Changing the mode answers the requests the new mode allows.
- An answered approval is a small shield on its call's row, not a card repeating the command.

### Conversations {#v0-0-11-conversations}

- Pictures fold into a row of thumbnails; click one to open it in place, with zoom.
- In a row of side-by-side conversations each column has its own ✕, and there is one scroll bar.
- Queued messages sit on the composer's top edge.
- Secretary Bot suggestions have buttons to act on them.
- Reports a member sends its lead no longer reach your inbox; the lead answers to you.

### Sidebar and pages {#v0-0-11-sidebar-and-pages}

- The places at the top stay put; only projects and machines scroll, under a line.
- The tree has indent guides, as in VS Code.
- A name you give an agent shows in the sidebar.
- A team whose task has no title of its own reads "agent · start time", not the project's name again.
- New task: projects are a short list you can search, and a new project is named after its folder.
- The inbox shades a whole row under the pointer.
- Subscription sign-in: Sign in, then Cancel, under the tabs.
- Some buttons (Copy, Continue as its own conversation) had an empty space where their icon belonged.
- macOS full screen no longer shows an empty white bar at the top.

## 0.0.10 {#v0-0-10}

*2026-12-09*

0.0.10 fixes things found in 0.0.9. Nothing new to learn.

### Claude subscription in the pool {#v0-0-10-claude-subscription-in-the-pool}

- **It no longer drops to `-p` on some tool calls.** When the model made a second tool call after the first had started, the second was never passed on: Claude Code waited, and after 10 seconds the turn ran again as `claude -p` and the account stayed on `-p` for 10 minutes. The call is now passed on as it is made.
- **Images stay in the interactive mode.** A picture is given to Claude Code as a file, so a conversation with an image no longer runs as `-p` (it did, for the rest of the conversation).
- **Back to the interactive mode sooner.** After a failure the account tries again after 1, 2, 5, then 10 minutes, not a flat 10, and one good reply clears it.
- The Subscriptions card no longer says which mode ran: Paddock picks and goes back by itself.

### Other subscriptions and keys {#v0-0-10-other-subscriptions-and-keys}

A point-by-point comparison with [magpie](https://github.com/yetone/magpie), whose approach the pool follows, found these:

- **ChatGPT / Codex.** A conversation too long for the model was read as a rate limit: every ChatGPT account rested in turn and Codex never compacted. Tools are sent the way Codex CLI sends them (one MCP tool with a `oneOf` schema made every request a 400). A reasoning effort the model does not have is fitted to one it has. After a failover, the next account no longer refuses the conversation's sealed reasoning for good.
- **Antigravity / Gemini CLI.** A spent quota pool rests only its own models; "Your quota will reset after 3h19m30s" is read as the reset time; tool schemas are sent as Google takes them; Gemini 4 reasons by level; a failed hourly project check no longer rests the account.
- **GLM Coding Plan.** A spent window or an empty balance rests the key until it resets, not for a few minutes over and over.
- **Anthropic API keys.** "Credit balance too low" moves on to the next key.
- **Claude Code on other vendors' models.** Its billing line stays out of the request (it broke the other vendor's prompt cache every turn); pictures returned by tools arrive as pictures, not as "[image]"; thinking that Claude did not sign is no longer handed back to it as signed.
- **Everyone.** A rest ends when it says, also after the Mac slept. A reply cut off in the middle is an error, not an empty answer. A "region not supported" refusal rests no account.

### Interface {#v0-0-10-interface}

- **Pages no longer jump as they open.** Subscriptions went from three columns to four, the request flow from narrow to wide, a moment after the page showed; so did Deliverables, Extensions, Devices, New task, Agent programs and Conversations. A page is now laid out right in its first frame.
- **Scrolling over a wide table or code block.** A swipe down scrolls the conversation, not the table sideways; a swipe sideways scrolls the table (it did nothing). One gesture, one direction. Tables and code blocks can be selected together with the text around them.
- **New task.** The title leads the page, with the project; the last step is *What the agents do*, and its box is the prompt.
- **Routing.** The Secretary Bot's requests are named for it in the request flow (they read "Another conversation").
- One gap under every page's title, and the title's buttons in its row. Routing and Conversations are tidy in a narrow window with the sidebar open. Installed skills say what they do in your language. On the phone: a short conversation starts at the top, folded approvals show whole cards, an extension's long lists fold.
- Extensions: an archived repository is no longer among the popular.

### Phone {#v0-0-10-phone}

- **Chat | Changes** sits in the conversation's head row, beside the side-question button; it had a row of its own.
- **Sheets keep clear of the home indicator and the keyboard**: the side question's message box and Add agent's buttons sat over it, and the review, fork and goal dialogs were wider than the screen.
- **The "/" and "@" menus float above the message box** instead of opening inside it and stretching it (on the desktop too).

### Not verified on real accounts {#v0-0-10-not-verified-on-real-accounts}

The pool fixes above were made and tested against stand-in services, not the vendors' own. If a subscription behaves oddly, Settings › Diagnostics › Report a problem copies what is needed.

## 0.0.9 {#v0-0-9}

*2026-12-09*

### When you update {#v0-0-9-when-you-update}

- **Empty teams from failed starts disappear.** A start whose lead fails now removes its team, and the Hub's start sweeps away teams that have no lead and no conversation.
- **Kimi's ask rules are removed.** 0.0.7 and 0.0.8 wrote ask rules for Write and Edit into Kimi's own config. On the first start agentd takes out the one list Paddock wrote, keeps everything else, and first saves a copy as `agents/kimi/config.toml.before-0.0.9` in your Paddock folder (written once). Paddock now asks before Kimi's writes itself, so Kimi no longer asks in your own terminal.
- **The two privacy switches now do something, and both are off.** *Mask secrets* and *Share subscriptions on the local network* in Settings › Privacy used to change nothing. Turn them on if you want them.
- **If you turned on *Mask secrets* in 0.0.8, it is off now.** The old switch did nothing and its setting is not carried over: turn it on again in Settings › Privacy.
- **The Extensions catalog comes from paddock.ing.** The Hub fetches it at most once a day, through the network proxy setting, and keeps an offline copy.

### Extensions {#v0-0-9-extensions}

The Library page is now **Extensions**.

- **Popular skills and MCP servers, one click.** A catalog of well-starred skills and MCP servers on GitHub, checked by hand and sorted by category, in rows: *Popular* and one row per category, with search and *See all*. A *New this week* row joins them once the published catalog is first refreshed after this release.
- **A detail before you install.** It shows what installing does (the SKILL.md and its links, or the command or URL and any secrets), who wrote it and under which licence.
- **One click for a skill.** It installs from its card, with an undo toast. An MCP server, a skill with a risk note, or a collection of more than five opens the detail first; in a collection you pick the skills.
- **Paddock links to the authors' repositories and installs from them.** A skill is fetched from a pinned commit; an MCP server runs the pinned command the catalog lists. Nothing is redistributed.
- **To every Agent program you use.** An install reaches each program on the machine, and each item says which ones it reached.
- **Updates say what changes** before they apply. *Installed* shows where each item came from and whether an update is waiting.
- **Remove everywhere** in one step.
- **From the phone too**, and from the terminal: `paddock extensions`.
- **The catalog is published at paddock.ing** and refreshed regularly. A Hub older than the app says it needs updating.

### Privacy {#v0-0-9-privacy}

- **Mask secrets** (off by default). The Hub's gateway swaps recognised secrets in what goes to a model vendor for placeholders such as `{{GITHUB_TOKEN_k3v9x2mq}}` and puts the real values back in the answer. The Agent and its tools see real values; the vendor sees placeholders. It covers vendors' keys and tokens, JWTs, private keys, `Bearer` headers, passwords in connection strings and `KEY=VALUE` secrets, in prompts, tool results and files; the same value keeps the same placeholder, so prompt caches still work. The conversation shows *N masked*. A request that cannot be read for masking is held back (503), never sent as written. Logs, diagnostics and exports are always masked. Secrets it does not recognise still go out.
- **Share subscriptions on the local network** (off by default). Other machines you pair can use this machine's pool. *Add a machine* shows a one-time code (10 minutes, used once); paste it on the other machine. The Hub listens on its own port (the gateway's port + 4, 3539 by default) only while the switch is on. Credentials never leave the lending machine, which picks the account and calls the vendor. Each machine shows what it used, can have daily limits, and is removed at once. The borrowing machine sees the pool on *Subscriptions*, after its own. Sharing a subscription beyond its owner may be against the provider's terms.
- **Report a problem** (Settings › Diagnostics › Feedback, ⌘K, the Help menu) shows what a report holds and opens GitHub's issue form, a mail or the clipboard with it. Paddock sends nothing itself.

### New task & sign-in {#v0-0-9-new-task-sign-in}

- **Permission per row.** Each Agent's permission is chosen in its own row, with Paddock's four modes (Bypass among them) for every program. *Set all* applies one to every row; a new worker takes the lead's mode; an advisor or reviewer shows read-only; a delegated teammate takes its row's mode.
- **"Add a review…"** The rule is added beside *Add an advisor…*; it used to read *Review when done…*.
- **The sign-in sheet.** Its foot is *Cancel* and one main action. While a sign-in waits the sheet is locked and *Cancel* stops it; when done it closes and marks the new card. Leaving the page cancels a waiting sign-in, so none is left out of sight.

### Subscriptions {#v0-0-9-subscriptions}

- **Refresh** reads every account's usage again now. An account that could not be read is tried again; one forced read at most every 5 seconds.
- **After a restart** the last usage shows at once, with its age. At start every vendor is read side by side, so a slow one no longer holds back the accounts after it, and opening the page on old data reads again. A read that changes nothing no longer rewrites `state.json`.

### Projects & devices {#v0-0-9-projects-devices}

- **The project list follows what is there.** A project is listed while it has a conversation or a team. *Remove from list* in its menu archives its conversations. A project whose folder is gone stays only while something in it still works, marked, with nothing new started in it.
- **Disk not connected.** A folder on a disk that is not connected is not treated as deleted: its project stays, marked *Disk not connected*, and nothing new starts in it.
- **Machine cards** are three lines, with the programs as one row of marks that unfolds, and one menu for ⋯ and right click. Cards have equal height, and raw agentd lines are gone.

### Agents {#v0-0-9-agents}

- **Browser tools on first use.** A conversation starts without the browser's 25 tools (about 4.4-4.9k tokens on every request for Codex, Kimi, Copilot and Goose) and gets them when it first uses the browser. They are kept across restarts, can be turned on from the ⋯ menu, and the header shows it.
- **Team tools without a restart.** A lone Codex that joins a team is started again on its conversation, with its context, to get them. Qwen Code and OpenCode have them from the start.
- **Kimi asks inside Paddock only.** Paddock asks before Kimi's writes itself; Kimi in your own terminal is no longer affected.

### Fixed {#v0-0-9-fixed}

- Starting from the Hub's own machine failed with "no node …" on every start in 0.0.8.
- The Secretary's conversation is named in the app's language with a real Hub too; on the phone it read English in Chinese.
- Errors say what happened and what to do, in plain words, for ssh, network, Hub, sign-in and vendor failures. The raw text stays in the tooltip or the log.
- Settings, Rules, Browser and New task no longer sit to the right of the other pages: every page's title and content start at one place.

### Under the hood {#v0-0-9-under-the-hood}

- A test holds every page's title and content in line.
- Several tests were made steadier: the sign-in cancel, the start-up read, the client soak test and the alignment test.
- Issue templates and `CONTRIBUTING.md` were added.

### Known limits {#v0-0-9-known-limits}

- Kimi Code keeps its first tools when it joins a team alone; the team tools come with its next new conversation.
- Tables in a reply cannot be scrolled sideways with the trackpad yet.
- Pi asks before edits in *Auto-allow edits* too.
- Not yet verified on real hardware: the red close button and ⌘W in full screen, scanning the pairing code with a phone camera, the network proxy on Windows.

## 0.0.8 {#v0-0-8}

*2026-12-09*

### Three things change when you update {#v0-0-8-three-things-change-when-you-update}

- **Your data moves to `~/.paddock`.** On macOS and Linux the first start moves `~/.config/paddock` there once and leaves a link at the old place. Nothing is moved while another Paddock still uses the old folder. `PADDOCK_HOME` works as before; Windows is unchanged.
- **A new pairing code.** The code a phone scans is short now and has Paddock's mark in the middle. A phone still on 0.0.7 or older cannot read it: press *Paddock on the phone is older? Show the compatible code*.
- **A program that is not connected to the pool is not started through it.** OpenCode, Kimi Code and the others are refused with a plain line until you connect them on *Agent programs* or choose their own sign-in. Before, such a program could quietly use its own service.

### New {#v0-0-8-new}

- **Logs you can send.** Settings › *Diagnostics*: Paddock keeps a log of what it did and what failed (7 days, 20 MB at most), and *Copy diagnostics…* shows you the text before it copies it. Prompts, replies and file contents are never logged; keys, tokens and passwords are masked. It writes little: nothing while idle, repeats are counted, not repeated.
- **Find your way in the sidebar.** Teams are folded until you look at one or it needs you; a folded team shows its most urgent state and a count; finished members fold into one line. A filter box sits above the tree, and the order no longer jumps while agents work.
- **The path at the top is a menu.** Click the project, the team or the agent to see what is beside and under it, and go there. ⌘K takes `@` for agents, `#` for projects and `>` for actions.
- **Deliverables you can sort through.** The page shows what agents handed in; *Other files* adds the rest. Filter by type, project or conversation, search by name, sort by time, type or name. Right-click for the menu: rename (the name shown, never the file), remove from the list, show in Finder.
- **Rules that explain themselves.** The Rules page says what a rule is and offers three to start from. The editor asks *when*, *where* and *what* in that order and sums the rule up in one sentence before you save.
- **More programs do more.** OpenCode, Kimi Code and Pi ask before changes. OpenCode, Qwen Code, Kimi Code, Copilot CLI, Goose, Pi and Hermes switch model inside a conversation. Codex on a model that is not OpenAI's gets its tools (it had none). *Agent programs* says for each program what it can do, as measured.
- **The Library keeps itself in step.** Skills and MCP servers reach the programs when you add, change or remove one; each item says which programs it reached; an MCP server is started and its tools are shown before it is saved; the files it changes are backed up first.
- **Members that are done go to sleep.** Settings › *Team* sets after how long (30 minutes at first).

### Changed {#v0-0-8-changed}

- **Graph**: at the size it opens, a card shows what its agent is doing (it showed only a name). Selecting a card no longer zooms out. The right column folds to an edge with the number of approvals waiting. In a narrow window a click shows a small card beside the agent.
- **Subscriptions**: an account that is back no longer shows as resting; usage is read as soon as the Hub starts; a card with no usage yet says why. Account order is one tidy line.
- **Quitting** stops the agents and closes the databases cleanly. Closing the window still leaves Paddock running.
- **Settings**: Secretary Bot sits after Messages; *Set as Hub* is on Devices only; the relay is described as *Use the relay when the phone is not on the same network*.
- Code blocks and diffs scroll sideways with the trackpad. Notices appear under the top bar, not over the last rows of a page.
- A lone agent carries fewer tools (about 1,200 tokens less on every request).
- `paddock logs`, `paddock diagnose`.

### Fixed {#v0-0-8-fixed}

- After the model or program of a conversation was changed, an agent added from it got its copy of the code inside another copy.
- A *Stop* pressed while an agent's request for approval was on its way left the conversation waiting for ever.
- Changing the model in place was reported as "switched account".
- A new rule chose Antigravity as its program. A rule could follow a hand-off the wrong way on older teams.
- The Rules page showed "agentd … not found" against an older Hub; it says the Hub needs updating.
- On the website: the demo opened with every team folded, a click covered the Graph with a large panel, and full screen had a band over the right side.

### Known limits {#v0-0-8-known-limits}

- Not yet verified on real hardware: the red close button and ⌘W in full screen, scanning the new pairing code with a phone camera, the network proxy on Windows, the move to `~/.paddock` on a machine with Claude sign-ins made through Paddock (if one shows as signed out, sign in again).
- A conversation of Codex, Qwen Code or OpenCode that started alone gets the team tools only after it is restarted, when a teammate is added later.
- Tables in a reply cannot be scrolled sideways with the trackpad yet.
- Pi asks before edits in *Auto-allow edits* too. Kimi Code asks before changes in its own terminal as well, once connected to the pool.
- Through the pool, Claude Code's replies arrive a whole message at a time.

## 0.0.7 {#v0-0-7}

*2026-12-09*

### Two things change when you update {#v0-0-7-two-things-change-when-you-update}

- **An agent's own sign-in is no longer in the pool by itself.** The pool uses the sign-ins you add through Paddock. The sign-in of Claude Code, Codex and the other programs on this machine shows on *Subscriptions* under *Found on this machine*, with a switch *Add to the pool*. If your pool used only such a sign-in, turn its switch on after updating. This keeps a `/login` in the program itself from changing who the pool is.
- **A team has one lead.** Teams that gained extra leads when you changed model are tidied at the first start: the conversation in use is the lead, the earlier ones are kept as its history.

### New {#v0-0-7-new}

- **Change the model or the program without disturbing the work.** Every agent of a team has two choices, *Program* and *Model*. A model the program can switch to changes in place; otherwise a new conversation takes the same place, and its name, role, team, queue and goal stay. The same control is in the conversation, on the Graph and in a new task.
- **Conversations side by side.** ⌘-click an agent, or *Open beside*, opens it as another column. There is no limit and no tabs; the row scrolls sideways, with a bar under it to drag. ⌘W closes a column, ⌥⌘← and ⌥⌘→ move between them.
- **Goal.** One goal per conversation: the agent keeps working until it says the goal is met. Claude Code and Codex use their own goal; other programs get Paddock's rounds. A goal can have a check command that must pass before it counts as done.
- **Review.** A *Review* button on the files a turn changed: choose what to review and who reviews, the agent itself or another agent (one on another vendor's model by default). The findings come back as a card with *Send back*. A team can have the rule *when done, X reviews, at most N rounds*.
- **Rules.** One page for work that starts by itself: at a time, on a push, a pull request or a failed CI run, when files change, or when an agent finishes. Schedules, event triggers and watches became rules; yours are carried over.
- **Out of allowance says so.** When no account can serve a model, the turn ends with *Out of allowance, back at HH:MM*, the conversation waits and goes on by itself at that time. Another account is used at once when there is one.
- **Network proxy** in Settings: follow the system, none, or your own address (http, https or socks5), with a *Test* button. Programs Paddock starts use it too.
- **Programs are told what the pool's models are.** Codex no longer warns that it has no metadata for `group/auto`; Claude Code, Goose, OpenCode, Kimi Code, Qwen Code, Pi, Copilot CLI, Hermes, Crush, Droid and Codewhale get each model's context window and abilities in their own format. Eleven programs were run for real to check this.
- **Finished team members go to sleep.** A member that has reported and been idle for 30 minutes stops its process and wakes when it is needed. *Clean up finished members' copies…* lists each member's checkout and removes only what you confirm.
- **The pairing code** is drawn as a round code of dots. It is a standard QR code.

### Changed {#v0-0-7-changed}

- **Subscriptions**: one list, the machine's own sign-ins first; denser cards, one line per usage window; *Add subscription* sits beside the type filter.
- **Routing**: *Try it* and *Switch accounts* are gone; how accounts take turns is set on Subscriptions. An empty tier of a group shows what serves in its place.
- **Conversation**: the row of actions is under each reply (it floated over the next message); the working line shows the time and the current step; queued messages, the plan and the goal sit above the composer; the agent tree column is gone, the sidebar's tree has the team, folded until you look at it or it needs you. Finished turns can fold to their answer (the page's ⋯).
- **Graph**: a click selects an agent and shows its panel at the side, a double click opens it. A conversation that was handed off is no longer drawn as a separate agent.
- **New task**: the cards are in three groups: team shape, goal, automatic.
- **Agents are given fewer tools**: `ask` and `publish` are gone; Claude Code and Codex use their own web search.
- **The red close button hides the window**, like ⌘W. Paddock keeps running in the menu bar; ⌘Q quits, and asks first when agents run or devices are connected. *Open at Login* is in the menu bar menu.
- Up to 25 Claude Code processes run at once on a 16 GB machine (it was 8), by memory; a request past that waits its turn.
- `paddock goal`, `paddock review` and `paddock rule` on the command line.

### Fixed {#v0-0-7-fixed}

- **A conversation stayed "working" for ever after the allowance ran out.**
- **Changing the model added a second lead.**
- **The same person showed twice in the pool**, and a sign-in whose person changed kept the earlier person's history.
- "8 Claude Code processes are running" errors, and accounts put to rest because of them.
- Through the pool, Claude Code ran in its costlier print mode on current builds. It runs in interactive mode again; replies arrive whole instead of word by word.
- With `group/auto`, nearly every Claude Code request went to the strongest model.
- A request the agent cancelled counted as a failure of the account; failed requests showed as blank nodes in the flow.
- Closing the Hub's window with the red button quit the Hub. On a joined machine, Settings › Devices froze while the Hub could not be reached.
- From another machine, opening a folder such as Downloads turned for ever, and a project could not be created.
- ⌘W in full screen left a black screen. Settings stuck to the left edge.
- Right-click did nothing on some rows.
- A goal set on Claude Code hung for two minutes.
- A file an agent wrote and then presented never counted as a deliverable.

### Known limits {#v0-0-7-known-limits}

- Through the pool, Claude Code's replies arrive a whole message at a time.
- Claude Code does not use a SOCKS proxy: give it an http:// address.
- OpenClaw, Droid and Qoder work wired to the pool in their own window; they cannot be run as a Paddock conversation (OpenClaw needs its own gateway, Droid and Qoder their own sign-in).
- Not yet verified on real hardware: the red close button and ⌘W in full screen on a display that is awake, the network proxy on Windows, scanning the new pairing code with a phone camera.
- Codex with its own adapter may say it cannot write instead of asking in *Ask before changes*; with Paddock's driver it asks. OpenCode, Kimi Code and Pi change files without asking in any mode; the mode menu says so.
- If the Hub is down, agents on other machines that use its pool stop until it is back.

## 0.0.6 {#v0-0-6}

*2026-12-08*

### New {#v0-0-6-new}

- **Machines that joined a Hub can run it.** From a joined machine with full permission you can add and remove subscriptions, switch the pool's settings and edit routing on the Hub. A device with view permission sees them and is told plainly what it may not do.
- **Sign-ins on other machines.** Paddock finds agent sign-ins on your other machines and offers *Add to the pool*. Codex and GitHub Copilot sign-ins are copied to the Hub; Claude's stays in its machine's keychain and is not copied.
- **Devices in two areas: Machines and Phones.** *Phones* holds the pairing code; the top bar has a pair-a-phone button. Each machine shows its Paddock version, and the Hub's card has an *Update* button that updates it from any machine with full permission.
- **Automatic routing groups.** `group/auto`, `group/best`, `group/balanced` and `group/fast` choose among the models your subscriptions offer and move on when an account runs out. You can create your own groups.
- **See where requests go.** Routing has a flow view (agents → groups → accounts), *Try it* to see which account a model name would reach without sending anything, and export / import of your routing (`paddock routing export | import | undo` on the command line).
- **Advisor.** A team can have an advisor: a read-only agent the others consult, and that reviews the work before the team reports it done.
- **Workflows.** Seven kinds of workflow were run end to end with real agents, and eighteen defects in them are fixed (loops that never ended or ended early, steps that lost their inputs, a schedule that fired twice).
- **Pictures in the conversation.** When an agent's message names an image file in its workspace, the picture shows under the message. Files an agent produces now appear in the conversation as cards (they showed only on the Deliverables page).
- **Our own download address.** Downloads, the install scripts and automatic updates use `dl.paddock.ing`, and fall back to GitHub. The list of checksums is signed.
- **Phone.** A phone can pair from a machine that is not the Hub; a `paddock://pair` link opens the app and pairs; *Add photos* opens the photo library; iPad pages are a centred column.

### Changed {#v0-0-6-changed}

- **Agent programs** is one page with a machine picker at the top right, instead of two modes.
- **Set as Hub** replaces "Make this the Hub…". A machine's row shows its name with grey tags (*This machine*, *Hub*).
- The pairing code's block has one line of instructions. Pairing reads the same everywhere: *Pair with your Hub*.
- In Chinese, the bypass mode is 免审批.
- Update files: one delta per release (from the release before); older versions download the full file.
- Much small print was shortened or removed.

### Fixed {#v0-0-6-fixed}

- **A phone set to Chinese showed English** (and so did the desktop app opened from Finder on a Chinese system).
- "forbidden: device permission is full" when adding a subscription from a joined machine; "import: gateway: 403" when switching pool settings from one.
- Your own machine showed as offline in the paired devices list.
- "Antigravity CLI" was listed twice.
- An approval that arrived while the phone's Board was hidden did not show until you switched tabs twice.
- On Android, the Back button stopped the agent that was working.
- On the phone: *Scan code* opened the scanner on the wrong tab, so nothing appeared; the tab bar covered the fields of a bottom sheet; taps near the edge of the model, mode and effort pills did nothing; the model pill was cut to "claud…"; an unreachable Hub showed internal addresses.
- Through the pool, a Claude Code agent could believe it was in the wrong folder.
- The Secretary Bot's own tool calls filled its conversation.

### Known limits {#v0-0-6-known-limits}

- Not yet verified on real hardware: the desktop app updating itself as a Hub from another machine, the command-line update on Linux and Windows, *Set as Hub* on Windows, and scanning with a real phone camera.
- A Hub that runs the command-line build of 0.0.5 cannot be updated from another machine until it is on 0.0.6.
- A copied Codex sign-in may be signed out on its original machine when the token is renewed. Sign in again there if that happens.
- Through the quota pool, Claude Code runs in its print mode on current Claude Code builds, which uses more of a plan's allowance.
- Codex in *Ask before changes* often says the workspace is read-only instead of asking, especially on small models. Tell it to request permission (it then asks before each change), or use *Edit*.
- On a phone, PDF and HTML deliverables open on the desktop only. iPad uses the phone layout. On Android, the app does not follow the system font size, and the tab bar keeps its old colours after a light/dark switch until the app restarts.
- If the Hub is down, agents on other machines that use its pool stop until it is back.

## 0.0.5 {#v0-0-5}

*2026-12-08*

### New {#v0-0-5-new}

- **Secretary Bot.** One standing bot per Hub that watches every team for you. Ask it what is going on; it briefs you when approvals, messages or errors come in, and puts its advice on an approval ("Secretary Bot suggests: allow") for you to take in one tap. It is off by default: turn it on in *Settings › Secretary Bot*, choose its agent and model, and decide whether it only advises or may answer routine approvals. It never answers a dangerous request or a mode request.
- **Build a team as you go.** *Add an agent…* in any conversation makes it a team. On the graph, drag a line from one agent to another to put it under that one, or use *Move under…* and *Detach from team*.
- **A single agent needs no starting prompt.** Start it and talk.
- **Background tasks.** What an agent leaves running after its turn shows in a *Background* panel, with its output and Stop.
- **Codex's review and goal.** *Review changes…* lists what Codex finds as a card; *Set a goal…* keeps Codex working toward an objective, with pause and clear.
- **The project's agents** beside a conversation: the tree column switches between this team and the whole project.
- **Planned teammates.** A lead + workers team shows the workers it was set up with as *Not started yet* until the lead hands out work.
- **Web search through the quota pool**, for Claude Code and Codex.
- **Machines.** One network of machines, one of them the Hub. *Make this the Hub…* sets another machine up over SSH (macOS, Linux and Windows); a machine that joined another Hub can pair a phone for it; the `paddock` command-line build is published with each release.
- **Website.** The download button fetches the file for your device; Android gets the APK directly.

### Changed {#v0-0-5-changed}

- **Ask before changes** is the default permission mode: a request that only reads inside the workspace goes ahead; edits and commands ask.
- **Paddock decides a conversation's mode.** Claude Code's own default mode (for example bypass) is no longer inherited; *Agent programs › Claude Code* offers to use it here too.
- **Stopped conversations** are visible as stopped, with Resume; sending a message resumes one.
- **Menus** are grouped and share the app's glass look; small print across the app is shorter.
- On a phone, *New team* and *Add* sit in the page, not above the title.

### Fixed {#v0-0-5-fixed}

- `model "claude/…" not offered` and `model "codex/…" not offered` when starting on a pool model.
- Through the pool, a lead could not call the team tools or delegate.
- *bypass · 30 minutes* said "Not supported by this data source"; with it, approval rules, *Always allow* with a scope, a rejection with a reason, question cards and batch answers now work against a real Hub.
- Deleting a conversation left it in the lists. The Board, the timeline and the graph can delete too.
- A message sent to a conversation in terminal mode failed; closing the agent's terminal did not return to the conversation.
- `@` showed no menu for a single agent or outside a git repository; the `/` menu cut descriptions short.
- Codex's "Falling back from WebSockets" warning.
- Adding a machine over SSH was killed as it started (status 137).
- After the Hub crashed, conversations looked alive.
- A sideways swipe went back or forward by accident.
- The thinking pill said *default*; a hover card named the lead *lead*; Paddock's team instructions filled the first message.
- About forty layout and wording defects found in a screen-by-screen review, most of them on the phone and in Chinese.

### Known limits {#v0-0-5-known-limits}

- Not verified on real hardware in this release: adding a machine over SSH and *Make this the Hub…* (the Windows path especially), features between two machines, system notifications and phone pushes.
- Through the quota pool, Claude Code runs in its print mode on current Claude Code builds, which uses more of a plan's allowance than its interactive mode.
- On a phone, PDF and HTML deliverables open on the desktop only.
- A Windows machine made the Hub over SSH runs only while that user is signed in.
- iOS is on TestFlight; the App Store version is in review.

## 0.0.4 {#v0-0-4}

*2026-12-08*

### New {#v0-0-4-new}

- **Send while the agent works.** A message sent during a turn can queue (after this turn), steer (into this turn, at its next step) or stop and send. Enter does the one you choose in *Settings › Messages*; ⌘Enter does the other. Claude Code and Codex can be steered; other agents read new messages between turns, and the menu says so.
- **A queue you can see.** Queued messages show under the conversation: send one now, edit it, reorder or remove it. Stop keeps the queue, paused, instead of dropping it.
- **Rewind, edit and fork from any message.** Hover a message (long-press on a phone) to copy it, edit and resend it, rewind code and conversation to it, or fork from it.
- **Find in a conversation** with ⌘F. Esc stops the running turn.
- **@ a file** of the worktree to attach it; **@ a teammate** at the start of a message sends it to them.
- **Slash commands** of Claude Code show in the `/` menu with the native driver too.
- **Side questions.** `/btw`, the header's button or ⌘⇧B asks about the work in a side panel: the agent keeps working and the answer stays out of the conversation. Insert an answer into the composer as a quote, or continue the side thread as its own conversation.
- **Sub-agents of every agent** show as cards with their latest step, opening to their steps and final message.
- **Context use** shows in the session header, with *Compact now*.
- **Each agent's own settings.** Effort and the agent's other options (fast mode, Codex's plan mode…) are in the composer. *Agent programs › Defaults* sets, per agent, the model, mode, effort, where auto-compact starts, turn and budget limits, extra directories and instructions, where the agent supports them.
- **Auto-compact for agents without their own.** Where an agent has no threshold setting but a compact command, Paddock runs it between turns at the threshold you set.
- **The quota pool, in detail.**
  - A session says how it reaches its models: *Quota pool*, *Direct* (the agent's own sign-in) or one vendor's accounts only. Forks, hand-offs and splits keep it. *Agent programs › Defaults* chooses among the three.
  - 1M-context models and Claude's fast mode work through the pool where the plan includes them, and say so when they fall back.
  - A window of one model family (*Week · Opus*) no longer rests the whole account.
  - *Switched account: A → B (used up)* gives the reason; the session header shows the share of an account's window this session used; each Subscriptions card shows the sessions on it now.
- **Claude Code's account check.** When Claude Code refuses to continue a conversation under another sign-in, Paddock says so and offers to open it in the terminal, continue in a copy, or retry after signing back in. The message is not lost.
- **An Inbox** at the top of Conversations lists what needs you: approvals, questions, errors, finished work, messages to you. Mark as read or snooze until something new happens; ⌘J jumps to the next one.
- **Notifications** for finished turns, errors, a subscription nearly used up and messages to you, each with its switch in Settings.
- **Working with a Hub on another machine.**
  - *Agent programs › Devices* shows which machine has which program, and installs on a chosen one.
  - *Browser* shows the Hub's browser, with a viewer to sign in to sites there.
  - A `localhost` link of a session on another machine opens through a forwarded port; *Devices* lists the forwards.
  - New projects choose their folder on the machine the agents run on.
  - *Also run agents on this computer* makes this computer a node of the Hub it is connected to.
- **Phone.** One title per page, with the system's back button. The Board starts a new team from its title bar; the graph is a page of its own, sized to read. Conversation filters fold behind one button. Approvals are tapped, not swiped.

### Fixed {#v0-0-4-fixed}

- A running Claude Code tool says *Running*, not *Waiting*; a Codex command's output shows as it comes.
- Compactions, retries, rate limits and mode or model changes show as quiet lines in the conversation.
- Tokens and cost in the session header are real.
- Images an agent produces show in the conversation.
- Several messages of an agent in a row are separate paragraphs; a list's two-digit numbers keep their point.
- Checkpoints and permissions answered by a rule are faint lines; a tool's path shows from the session's directory.
- The timeline zooms with a pinch in a browser.

## 0.0.3 {#v0-0-3}

*2026-12-07*

### New {#v0-0-3-new}

- **Sign in right in the app.** *Subscriptions › Add subscription* is one form: pick a vendor, then sign in with an account or paste an API key.
  - ChatGPT and Claude sign in through the browser; the window comes back by itself, and Codex doesn't need to be installed.
  - GitHub Copilot shows a code to enter on GitHub.
  - Coding plans and API keys (GLM, Kimi, DeepSeek, MiniMax and more) take a key.
- **Edit subscriptions.** A card's *…* menu changes a key, removes a key you added, or signs out of an account you signed in to in Paddock.
- **Account order.** When a plan has several accounts, choose how they take turns: smart, in order, take turns, least used first, or even pace.
- **A menu bar and tray icon** shows what the team is doing and the approvals waiting. ⌘W closes the focused terminal tab, or hides the window.
- **Terminal panel.** Terminals (an agent's own TUI, shells) open as tabs in a panel docked at the bottom of the main window. Drag its top edge to resize, minimize it to its tab strip, or pop a tab out into its own window. Terminals are dark by default.
- **Easier SSH hosts.** The add-a-machine sheet lists the hosts from your `~/.ssh/config` in a short list you can filter. Picking one fills in user@address and its name. An optional password field is used once to install Paddock's key and is never saved.
- **Machines in the sidebar.** Right-click a machine to rename it or open a terminal on it. The "This machine" prefix is gone, and folding *Machines* also folds *Add a machine*.
- **Another computer as your Hub.** *Pair a device* now has a *Copy link* button with the full pairing link; paste it on the other computer under *Devices*.

### Fixed {#v0-0-3-fixed}

- Pinching on the trackpad zooms the timeline without holding Cmd, and the graph zooms at the same rate.
- Quota windows that cover part of a plan are named: *Week · Opus*, *5h · Gemini*, *5h · Claude & GPT*.
- Agent programs lists the installed ones first.
- After setting up this computer, Paddock offers to import the conversations you had in Claude Code, Codex and other agents.
- A session is idle before its turn reports as ended, so a restore or the next prompt right after it no longer reports "a turn is running".
- Quieter Settings: the Appearance hints are gone, and the relay reads "End-to-end encrypted, nothing leaks".

## 0.0.2 {#v0-0-2}

*2026-12-07*

### New {#v0-0-2-new}

- **More accounts, switched automatically.** Sign in to more Claude or ChatGPT accounts from *Subscriptions & quotas › Add*, and choose how they take turns: smart, in order, take turns, least used first, or even pace. An agent on its own subscription can now move to your next account of the same vendor when one runs out, without using the quota pool.
- **A browser for agents.** Paddock runs its own Chrome, Edge, Chromium or Brave with a profile that keeps your sign-ins. Agents on this computer drive it through a `browser` tool. The new *Browser* page shows its tabs as they work.
- **The desktop app is the Hub.** Phones pair with the app directly, on the same network or through the end-to-end encrypted relay when you're away. You no longer need to run `paddock hub`.
- **SSH hosts that take a password.** If a host refuses every key, Paddock asks for its password once, installs its own key, and never stores the password.
- **Rename machines.** Right-click a machine on the *Devices* page to rename it. This computer now shows its own name instead of "local".
- **Invite codes from the app.** The app now accepts machines that join with an invite code, and the join command includes this computer's address.
- **New downloads.** Separate macOS installers for Apple silicon and Intel, plus a portable Windows zip.

### Fixed {#v0-0-2-fixed}

- Opened from Finder or a launcher, the app now finds agents installed in `~/.local/bin`, Homebrew and npm. Claude Code and Codex no longer show as "not installed".
- Clearer wording when adding an SSH host or using an invite code; agent rows no longer show the protocol label.
