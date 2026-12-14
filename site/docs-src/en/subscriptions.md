# Quotas and the pool

The **pool** is the accounts Paddock sends model requests through. It lives on the Hub and every machine of your network shares it. **Quotas** in the sidebar shows each account, its usage and its state. Where each request goes is on the separate [Routing](routing) page.

![Quotas: the pool's figures, the summary, one card per account](/img/docs/subscriptions-en.jpg)

## The page {#page}

- One line of figures at the top: how many accounts, how many are available and how many rest, today's tokens, and what they come to at API prices.
- The summary: the 5-hour and weekly average left, the tightest account, and the next renewal.
- A grid of cards, one per account. **Add subscription** and **Import from tools…** are at the top right; **Refresh** reads every account's usage now.

## Two kinds of sign-in {#kinds}

- **Found on this machine**: the agent programs' own sign-ins on this computer (Claude Code, Codex, Antigravity, Gemini CLI, Grok, Copilot). They are **not** in the pool until you turn on **Add to the pool** on the card. A card that is off is dimmed and says who is signed in there. So a `/login` in the program itself does not change the pool unless its switch is on.
- **Added through Paddock**: accounts you sign in to with **Add subscription**, API keys, coding plans and local models (Ollama and others).

To add one: **Add subscription**, choose the vendor, then sign in with the account or paste the key. **Sign in** opens the vendor's sign-in page in your browser. While it waits, the sheet stays open: **Cancel** stops the sign-in, and leaving the page cancels it too. When the sign-in is done, the sheet closes by itself and the new account's card is marked.

Sign-ins found on your other machines show under **On other machines, not in the pool**. Adding one copies it to the Hub over the encrypted link, after you confirm. Claude Code's sign-in cannot be copied: its button signs in on the Hub instead.

A pool borrowed from another machine on the local network shows as one more card, **From <machine>**. See [Privacy](privacy#share).

## A card {#card}

The program's logo, the account's name, where it comes from, its plan and its state; the **5 hours** and **week** windows side by side, each with a bar, how much is left and when it resets (or the balance for prepaid keys); at the foot, when it renews and its requests today.

**Click a card** for its details, in a popover by the card (a sheet on the phone): whether it is in the pool, its **Priority** (**Use first**, normal, **Use last**), every window, its renewal date, its cost tier, and **Pause**: a paused account gets nothing from Paddock until it is resumed. The details float over the page; the grid does not move.

The Hub reads every account's usage every 5 minutes. After a restart the last usage read shows at once, with its age (**Last read …**) until the next read.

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

When a vendor has several accounts, **Account order** on this page picks which goes first (a [routing group](routing#groups) can set its own):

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
