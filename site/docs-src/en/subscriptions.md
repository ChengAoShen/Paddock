# Subscriptions and the pool

The **pool** is the accounts Paddock sends model requests through. It lives on the Hub and every machine of your network shares it. **Subscriptions** in the sidebar shows each account, its usage and its state.

![Subscriptions: this machine's own sign-ins first, then the accounts added through Paddock](/img/docs/subscriptions-en.jpg)

## Two kinds of sign-in {#kinds}

- **Found on this machine**: the agent programs' own sign-ins on this computer (Claude Code, Codex, Antigravity, Gemini CLI, Grok, Copilot). They are **not** in the pool until you turn on **Add to the pool** on the card. A card that is off is dimmed and says who is signed in there. So a `/login` in the program itself does not change the pool unless its switch is on.
- **Added through Paddock**: accounts you sign in to with **Add subscription**, API keys, coding plans and local models (Ollama and others).

To add one: **Add subscription** (beside the type filter), choose the vendor, then sign in with the account or paste the key. **Sign in** opens the vendor's sign-in page in your browser. While it waits, the sheet stays open: **Cancel** stops the sign-in, and leaving the page cancels it too. When the sign-in is done, the sheet closes by itself and the new account's card is marked.

Sign-ins found on your other machines show under **On other machines, not in the pool**. Adding one copies it to the Hub over the encrypted link, after you confirm. Claude Code's sign-in cannot be copied: its button signs in on the Hub instead.

A pool borrowed from another machine on the local network shows as one more card, **From <machine>**. See [Privacy](privacy#share).

## A card {#card}

The account's name, its requests today, one line per usage window (5-hour, weekly, monthly…) with how much is used and when it resets, or the balance for prepaid keys, and the tokens and their cost at API prices. The top of the page adds them up.

The Hub reads every account's usage every 5 minutes. After a restart the last usage read shows at once, with its age (**Last read …**) until the next read. **Refresh**, beside **Add subscription**, reads every account's usage again now, and tries again an account that could not be read.

## States {#states}

| State | Meaning |
|---|---|
| Available | Requests can go to it |
| Resting | It was refused just now and sits out for a while |
| Quota used up | A usage window is full; it rests until the vendor's reset time |
| Rate limited | The vendor asked to slow down; a short wait |
| Out of credit | A prepaid balance ran out |
| Sign-in refused | The vendor no longer accepts the sign-in: sign in again |
| The provider is failing | The vendor answers with errors |

**Resting** means: the vendor refused a request, so Paddock leaves the account out and uses the next one. A full window rests until its reset time; rate limits and errors rest for a short wait that grows if they repeat. A request the Agent cancelled never counts against an account. A resting account keeps its place on the page.

## Account order {#order}

When a vendor has several accounts, **Account order** on this page picks which goes first:

| Order | Who goes first |
|---|---|
| Smart (default) | The account whose fullest window resets soonest, so no quota expires unused |
| In order | The first in the list; the next only when it cannot serve |
| Round robin | Each in turn |
| Least used first | The one used least |
| Pace quotas | The one with the most left per hour until its reset |

Whatever the order: resting accounts and accounts whose window for that model is full are left out, and accounts above 98 % go last. A conversation goes back to the account that answered it last (for up to an hour idle), so the vendor's prompt cache is used.

## When everything is used up {#out}

When no account can serve the model within 5 minutes, the turn ends with "Out of allowance, back at HH:MM", the conversation waits, and Paddock tells the Agent to go on at that time. See [Conversations](conversations#allowance).

## Claude Code through the pool {#claude}

A Claude subscription in the pool is served by Claude Code on the Hub, run in its interactive mode, which uses less allowance than `claude -p`. Replies then arrive a whole message at a time. When a conversation has images, or the interactive mode fails to start or stalls, Paddock switches to `-p` for a while by itself and goes back later; there is nothing for you to do. Each switch and its reason is in the log.

How requests pick a model: [Routing and groups](routing).
