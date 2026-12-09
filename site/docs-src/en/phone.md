# Phone

The phone app follows your Hub: the board, conversations, approvals and the pool, with notifications when an Agent needs you. It does not run Agents itself.

![Paddock on a phone: approvals on the board](/img/phone-board-en.jpg)

## Pair {#pair}

1. Install Paddock on the phone ([Install](install#phone)).
2. On the Hub's computer open **Devices › Phones**. The pairing code is already there.
3. On the phone choose **Pair with a Hub**, tap **Scan code** and point the camera at the code.

The phone is paired and shows the Hub's work. The code works once. **New code** makes another.

Before you scan, the menu under the code picks what the phone may do: **Can do everything** (the default), **Can answer approvals**, or **Can only look**. You can lower it later, or **Revoke…** the phone, from its row on the same page.

## The short code and the compatibility code {#codes}

Paddock 0.0.8 shows a short pairing code: a plain white plate of round dots with Paddock's mark in the middle (a standard QR code). It holds a fingerprint of the Hub's key and a one-time secret; the phone checks the Hub's signed keys against it before it connects.

A phone app older than 0.0.8 cannot read it. Under the code, **Older Paddock on the phone? Show the compatibility code** shows the earlier, longer code, which every version reads.

## On the same network, and away from it {#relay}

The phone tries, in order: the local network, the addresses it knows (a private network such as Tailscale), then the **relay**.

The relay (`relay.paddock.ing`, on Cloudflare) passes data between the phone and the Hub when they are not on the same network. Everything is end-to-end encrypted between the two: the relay forwards what it cannot read, and holds it for at most two minutes when the other side is briefly offline. Turn it off with **Settings › Phones & remote › Use the relay when the phone is not on the same network**; the phone then needs the same local or private network.

## Approving from the phone {#approve}

The **Board** tab lists the waiting approvals with **Allow** and **Deny** on each card, and **Allow all** or **Deny all** per Agent. The other tabs are **Conversations**, **Subscriptions** and **Me**. Notifications say which Agent needs you; turn them off in Paddock's **Settings › Notifications** or in the phone's settings.

## Just looking {#sample}

Without a Hub, **Look around first** opens a sample workspace on the phone where nothing runs.
