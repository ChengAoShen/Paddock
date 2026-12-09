# Pool and routing

Every model request of every agent in the pool goes through the gateway on the Hub (`internal/gateway`). The gateway picks a model and an account for it, sends it, and logs where it went and why. This page says how. Code comments are the source: `internal/gateway/routing.go` (the steps), `auto.go` (automatic groups), `difficulty.go` (tiers), `internal/pool/pool.go` (strategies), `internal/claudebridge` (Claude subscriptions).

## Accounts are people

A subscription account is who the vendor says is signed in, not the folder the sign-in lives in (`internal/providers/roster.go`, `identity.go`): Claude's account within its organization, ChatGPT's account and email within its workspace, Copilot's GitHub login. The same person signed in at two places is one account with two homes. A home whose person changes moves to that person's account; nothing of the one before (requests, windows, rest) goes with it. Of an account's homes, the ones Paddock made come first, and the program's own default home comes last.

Sign-ins found on the network's other machines are listed under the pool and offered once, never added by themselves. Adding one copies its sign-in to the Hub over the encrypted link after a confirmation; a Claude Code sign-in cannot be copied, so its button signs in on the Hub instead.

## The programs' own sign-ins

A program's own sign-in on this machine (kinds `claude`, `codex`, `antigravity`, `gemini-cli`, `grok`, `copilot`) is in the pool only when its switch is on (Subscriptions, "In the pool"; `config.OwnLogins`). Out of the pool, its card is dimmed and says who is signed in there. A `/login` in the program itself therefore changes nothing in the pool unless that switch is on. Direct conversations always use the program's own sign-in.

## Groups

A model name an agent asks for resolves to targets (provider, model). A group is a name for several of them: `group/<id>`.

**Automatic groups** exist without setup and are computed from the models the pool serves now (`auto.go`):

| Group | What it holds |
|---|---|
| `group/best` | every model, strongest first (`internal/modelinfo` strength ranking); a request fails over down the ranking |
| `group/fast` | the light models (haiku, mini, flash…), the most capable first, then the rest weakest first |
| `group/balanced` | the models between the strongest class and the light one, then the strongest, then the light |
| `group/auto` | routes by difficulty: light → `group/fast`, standard → `group/balanced`, heavy → `group/best` |

Models that do not chat (embeddings, speech, images…) are left out; each holds at most 8 models. Within an automatic group a weaker model's account is never put before a stronger model's.

A group of the same id in `gateway.json` customises an automatic one: for `auto` its three tiers; for the others, models pinned in front of the ranking. Removing it resets the group.

**Custom groups** are members (`provider/model` or other groups) with a strategy, or three tiers. **Fallback** is a group or model tried only after every member is used up, resting or failing.

**Tiers and their fallback**: a tier that serves no model now, or whose every account is resting or used up, gives way to the next choice with room: the group's other tiers (standard, heavy, light), then the automatic group of the request's tier, then the other automatic groups. The route log says so (`tier_empty`, `tier_resting`). When nothing has room the request goes to the tier's own ref and waits or fails there (`tier_none`).

## How difficulty is judged

A request to a tiered group is scored from the request itself; no model is asked (`difficulty.go`). The newest text the person typed is what is read; blocks the agent adds itself (`<system-reminder>`, `<environment_context>`, AGENTS.md instructions) are skipped.

Straight to **light**: a background model asked (haiku, `-nano`, `flash-lite`), or the agent's own housekeeping prompt (titles, topic checks, conversation summaries, Codex's compaction).

Otherwise points add up:

| Signal (code) | Points |
|---|---|
| context ≥ 60k tokens (`context`; the size is the group's `heavy_tokens`) | +3 |
| context ≥ a third of that | +1 |
| typed prompt ≥ ~2k tokens (`long_prompt`) | +2 |
| typed prompt ≥ ~400 tokens | +1 |
| very short prompt (< 8 tokens, at most 2 messages) (`very_short_prompt`) | −2 |
| short prompt (< 15 tokens, at most 2 messages) (`short_prompt`) | −1 |
| a fenced code block of 40 lines or more (`long_code`) | +1 |
| images (`images`) | +1 |
| no tools offered (`no_tools`) | −1 |
| 60 messages or more (`turns`) | +1 |
| heavy words (refactor, architecture, debug, why, root cause, race, deadlock, optimise, migrate, concurrency, prove, algorithm, security…, and the Chinese ones) (`heavy_words`) | +2 for one, +3 for two or more |
| else a light word (rename, typo, format, translate, lint, bump…) (`light_word`) | −2 |
| effort minimal, low or none (`effort`) | −2 |
| effort high, xhigh or max, only when the score is already above 0 (`effort`) | +2 |

Score 3 or more is **heavy**, −2 or less is **light**, the rest **standard**. Effort alone never makes a request heavy: Claude Code asks for high effort on every request.

## Strategies

Each provider's accounts, and each group's, are ordered by one strategy (`pool.OrderFor`; set on Subscriptions for a provider, in the group for a group; default `smart`):

| Strategy | First |
|---|---|
| `smart` | the account whose fullest window resets soonest, so allowance that would expire unused is spent first |
| `order` | as listed; the next only when the one before cannot serve |
| `rotate` | each in turn |
| `usage` | the least used |
| `pace` | the most allowance left per hour until its reset |

Under every strategy, resting accounts are dropped, and so are accounts a window that limits the model has used up (the plan's 5-hour or weekly window, or a model family's own, such as "Week · Opus": that keeps Opus off the account, not Sonnet). Accounts at 98 % or more go last. Under `smart`, `usage` and `pace`, accounts whose use no window tells (API keys) go by what was sent to them lately.

## Spreading by active conversations

Windows are read every few minutes, so new conversations started between two readings would all land on one account. Under `smart`, `usage` and `pace`, an account with 4 more conversations on it (active in the last half hour) than another goes after it (`pool.LoadStep`).

## Stickiness

A conversation goes back to the account that answered it last, so the vendor's prompt cache is read again rather than paid for in full on another account. It is remembered for an hour of idleness. Stickiness wins over the strategy's order only: never over a resting, used-up or ≥98 % account, and in an automatic group never over the ranking (a conversation is not kept on a weaker model). A Claude conversation moved to another account is told in full to that account's Claude Code.

## Out of allowance: holds and resume

A refusal rests the account (until the vendor's reset for a used-up window; a short, growing wait for rate limits and errors) and the next account is tried. A request the agent cancelled counts against no account.

When no account can serve the model for more than 5 minutes, the gateway ends the agent's turn in words it stops on (it does not let the agent sleep for hours on a `Retry-After`) and keeps a **hold** for the session: until when, and who rests why (`allowance.go`, `GET /paddock/holds/{session}`). The conversation then waits idle, its queue holds, and at that time a short "continue" goes to the agent by itself; the previous turn is not sent again (`internal/agentd/allowance.go`). Stop ends the wait; a message you send meanwhile is tried at once. The wait survives a restart of agentd.

## The Claude bridge

Claude subscriptions are served by driving the signed-in Claude Code on the Hub, one process per conversation (`internal/claudebridge`, ported from Magpie). Each account is a `CLAUDE_CONFIG_DIR`.

- **Interactive by default.** Claude Code's interactive mode is driven in a terminal: Anthropic counts it at about half the plan allowance of `claude -p`. Claude Code 2.1.339 and later no longer load the tap that streamed replies, so each reply is read from Claude Code's transcript and told **whole**, a message at a time, not word by word.
- **Tool calls**: the agent's tools are offered to Claude Code through a local MCP server. When the model calls one, the reply ends there and the run waits; the agent's next request carries the result, which is matched to the waiting run.
- **Fallback to `-p`**: print mode is used when it is chosen in config, when the conversation has images, and for 10 minutes on an account whose interactive mode failed to start or stalled on that Claude Code version. The Subscriptions card says when an account's runs fell back, and why.
- **Process cap**: the most Claude Code processes at once is half the machine's memory over 320 MB, between 4 and 64 (25 on a 16 GB machine; `maxruns.go`; config `max_runs` overrides). A new run takes a free place, else an idle run's, else that of a run waiting more than a minute on tool results, else it **waits in line**, first come first served, as long as the agent waits. Only a line that has not moved for 10 minutes is answered "busy", and the agent is told to retry; no account is rested for it.

## Proxy

Paddock connects to the internet through one setting (Settings, Network; `internal/netproxy`): the system's proxy (default), none, or a custom `http://`, `https://` or `socks5://` address with a no-proxy list. The programs Paddock starts get the matching proxy variables, with the gateway's address in `NO_PROXY`. Loopback and local addresses never use the proxy, nor do Paddock's own links (Hub, nodes, devices, SSH). Claude Code does not use a SOCKS proxy: give it an `http://` address.

## The route log and reason codes

Every routed request is one entry: when, the Paddock session (and the agent's own session id), the model, the account, the result, why, how long. No request or answer content and no credential is kept. Entries are written one JSON line each to `<data folder>/routes/YYYY-MM-DD.jsonl` and kept 7 days (`routedisk.go`; `GET /paddock/routes?day=…&session=…`).

Each reason is sent as words (for older clients) and as codes the app translates (`reasons.go`):

- why that account: `failover` (earlier tries failed), `sticky`, `first_by` (the strategy), `others_resting`, `waited` (for a Claude Code process), `model_gone` (the vendor no longer has the model), `no_provider`;
- a session's account changed or stayed: `sticky`, `order`, `used_up`, `error`;
- an automatic group's choice: `failed_before`, `sticky`, `strategy`, `others_resting`, `passed` (a stronger model passed over);
- tier fallback: `tier_empty`, `tier_resting`, `tier_none`;
- difficulty signals: the codes in the table above, and `background_model`, `background`, `no_signal`.

Cancelled requests are logged as cancelled, not as failures.
