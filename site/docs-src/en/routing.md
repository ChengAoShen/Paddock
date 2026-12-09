# Routing and groups

Every model request of an Agent that uses the pool goes through the gateway on the Hub. The gateway picks a model and an account for it, sends it, and records where it went and why. **Routing & groups** shows those decisions and lets you shape them.

![Routing & groups: where requests go, the groups, the last decisions](/img/docs/routing-en.jpg)

## Groups {#groups}

A group is one name for several models, written `group/<name>`. Give an Agent a group instead of a model and the right one is picked for each request.

Four groups are there without any setup, made from what your pool can serve now:

| Group | What it holds |
|---|---|
| `group/best` | Every model, the strongest first; on a failure it moves down the ranking |
| `group/fast` | The light models (haiku, mini, flash…), the strongest of them first |
| `group/balanced` | The models between the strongest tier and the light one, then the strongest, then the light |
| `group/auto` | By difficulty: light requests to fast, standard to balanced, heavy to best |

Models that cannot chat (embeddings, speech, images) are left out, and each group holds at most 8 models.

## How auto judges difficulty {#difficulty}

`group/auto` scores the request itself and asks no model. It reads what you typed last, not what the agent program added. A request for a background model, or the program's own chores (a title, a summary, compaction), is light. Otherwise long context, long prompts, long code blocks, images and words like refactor, architecture, debug or root cause push it up; very short prompts and words like rename, typo or translate push it down. A high reasoning effort alone does not make a request heavy.

## Your own groups {#custom}

- **Customise** an automatic group: pin a model to go first (the ranking stays behind it), or for `group/auto` pin each tier to a model. **Reset to automatic** undoes it.
- **New group**: members in order (a `vendor/model` or another group) and how they take turns, or one model per tier ("By difficulty"). A fallback is used only when every member is used up, resting or failing.

When a tier has no model that can serve now, the request goes to the group's other tiers, then to the automatic groups, and the routing log says so.

## The log {#log}

**Last decisions** lists recent requests: the conversation, the model, the account, the result and the reason ("same account as last time, its prompt cache is there", "the others were resting or used up"…). Click one to open its conversation. The log keeps 7 days and never holds what was said or any key.

**Export routing…** copies your groups and settings (no accounts or keys) to move them to another Hub; **Import routing…** brings them in, with a preview and **Undo import**.
