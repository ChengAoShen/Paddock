# Phone

The phone app follows your Hub: the overview, the board, conversations, approvals, the plan and the pool, with notifications when an Agent needs you. It does not run Agents itself.

![Paddock on a phone: approvals on the board](/img/phone-board-en.jpg)

## Pair {#pair}

1. Install Paddock on the phone ([Install](install#phone)).
2. On the Hub's computer open **Devices › Phones**. The pairing code is already there.
3. On the phone choose **Pair with a Hub**, tap **Scan code** and point the camera at the code.

The phone is paired and shows the Hub's work. The code works once. **New code** makes another.

Before you scan, the menu under the code picks what the phone may do: **Can do everything** (the default), **Can answer approvals**, or **Can only look**. You can lower it later, or **Revoke…** the phone, from its row on the same page.

## The short code and the compatibility code {#codes}

Paddock shows a short pairing code: a plain white plate of round dots with Paddock's mark in the middle (a standard QR code). It holds a fingerprint of the Hub's key and a one-time secret; the phone checks the Hub's signed keys against it before it connects.

A phone app older than 0.0.8 cannot read it. Under the code, **Older Paddock on the phone? Show the compatibility code** shows the earlier, longer code, which every version reads.

## On the same network, and away from it {#relay}

The phone tries, in order: the local network, the addresses it knows (a private network such as Tailscale), then the **relay**.

The relay (`relay.paddock.ing`, on Cloudflare) passes data between the phone and the Hub when they are not on the same network. Everything is end-to-end encrypted between the two: the relay forwards what it cannot read, and holds it for at most two minutes when the other side is briefly offline. Turn it off with **Devices › Phones › Use the relay when the phone is not on the same network**; the phone then needs the same local or private network.

## The four tabs {#tabs}

| Tab | What it has |
|---|---|
| Overview | The widgets, two columns wide, only to look at: the Secretary Bot's widget shows its last reply, and a tap opens its conversation |
| Board | **Teams** (what needs you first, then every conversation by project), **Timeline**, **Graph** and **Columns** |
| Reports | What each piece of work came to; a tap opens a report. See [Reports](overview#reports) |
| Me | The plan, Quotas, Routing, Agent programs, Devices, Extensions, Deliverables and Settings |

Dialogs come up from the bottom of the screen. Where a page shows ⓘ, a tap on it shows the explanation.

## Approving from the phone {#approve}

**Board › Needs you** lists what waits for you. Tap one to answer it in a sheet from the bottom, and go on to the next. Notifications say which Agent needs you; turn them off in Paddock's **Settings › General** or in the phone's settings.

## Just looking {#sample}

Without a Hub, **Look around first** opens a sample workspace on the phone where nothing runs.
