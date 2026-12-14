# Routing and groups

Every model request of an Agent that uses the pool goes through the gateway on the Hub. The gateway picks a model and an account for it, sends it, and records where it went and why. **Routing** in the sidebar shows those decisions and lets you shape them. The accounts themselves are on [Quotas](subscriptions).

![Routing: where requests go, the groups, the recent requests](/img/docs/routing-en.jpg)

## Where requests go {#flow}

A flow in four columns, left to right: **who asked** (an Agent, the Secretary Bot, another conversation, something outside Paddock) → **the model or group it asked for** → **the model that answered** → **the account**. Each link is as thick as its share of the requests, in the vendor's colour; a request an account refused and passed on is a dashed link. Each account shows its 5-hour and weekly bars; a resting one is greyed, with when it is back.

Pick **5 min**, **1 hour** or **Today** above it. Hover a box or a link for its numbers; click a conversation to open it, or an account for the same details as on Quotas.

## Groups {#groups}

A group is one name for several models, written `group/<name>`. Give an Agent a group instead of a model and the right one is picked for each request. Hover a group in the list and the flow lights up the path it takes.

Four groups are there without any setup, made from what your pool can serve now:

| Group | What it holds |
|---|---|
| `group/best` | Every model, the strongest first; on a failure it moves down the ranking |
| `group/fast` | The light models (haiku, mini, flash…), the strongest of them first |
| `group/balanced` | The models between the strongest tier and the light one, then the strongest, then the light |
| `group/auto` | By difficulty: light requests to fast, standard to balanced, heavy to best |

Models that cannot chat (embeddings, speech, images) are left out, and each group holds at most 8 models. **Customise a copy** of an automatic group pins a model to go first (the ranking stays behind it), or for `group/auto` pins each tier to a model; **Reset to automatic** undoes it.

## A group's drawer {#drawer}

Click a group, or **New group**, and its drawer opens at the right:

1. **Name**.
2. **Candidates**: a model and, if you like, one account of it. Drag them into order. A group can instead send each request to the model set for how hard it is (**By difficulty**).
3. **How to pick**: **Strict order**, **Smart quota savings** (the quota that renews soonest first, so none expires unused), **Round robin**, **Steady quota usage** or **Cheapest** (subscriptions first, then the lowest list price).
4. **When to move on to the next**: when an account has less than X % left, or after N errors in a row. An account past either goes behind the others until it recovers.
5. **Default for**: **Team leads**, **Teammates**, or **Titles and summaries**. When one of them asks for `group/auto`, it gets this group instead.
6. **Try it now**: who it would pick now, candidate by candidate, picked or skipped and why.
7. **Save**, **Cancel**, **Delete group**.

When every candidate is paused, a request is refused and the page says which ones and why; resume one on Quotas.

## How auto judges difficulty {#difficulty}

`group/auto` scores the request itself and asks no model. It reads what you typed last, not what the agent program added. A request for a background model, or the program's own chores (a title, a summary, compaction), is light. Otherwise long context, long prompts, long code blocks, images and words like refactor, architecture, debug or root cause push it up; very short prompts and words like rename, typo or translate push it down. A high reasoning effort alone does not make a request heavy.

When a tier has no model that can serve now, the request goes to the group's other tiers, then to the automatic groups, and the routing log says so.

## Recent requests {#log}

**Recent requests** is a table: time, from, group, model, account, tokens. Click a row and **Why it went here** floats by it: who asked for what, what was picked, the gateway's own reason ("same account as last time, its prompt cache is there", "the others were resting or used up"…), and a way to open the group. The log keeps 7 days and never holds what was said or any key.

**Export routing…** copies your groups and settings (no accounts or keys) to move them to another Hub; **Import routing…** brings them in, with a preview and **Undo import**.

On the phone, where requests go is a list grouped by account, with the groups under it.
