# Privacy and security

Paddock runs on your own machines. It has no account to sign up for and sends no statistics, telemetry or crash reports. The full policy is on the [privacy page](/privacy/).

## What leaves your machines {#leaves}

- **Requests to the vendors you use.** The agent programs and the pool send your prompts and code to the model vendors you signed in to or added a key for, under those vendors' own terms. Nowhere else.
- **The relay, if it is on.** When a phone or laptop is not on the Hub's network, their traffic passes through `relay.paddock.ing`, end-to-end encrypted: the relay forwards what it cannot read. Turn it off in **Devices › Phones**.
- **Notifications, if you allow them.** A short note ("an Agent needs your approval") goes from the Hub through the relay to Apple's or Google's push service. Its title and text are not encrypted on that path.
- **Updates.** The app and the command-line program ask Paddock's download mirror (`dl.paddock.ing`), or GitHub when it does not answer, whether there is a new version, and check every download's signature.
- **What you set up.** GitHub, when a rule watches pull requests or CI; npm, PyPI or Docker when an MCP server or a program you install comes from there.

## What stays {#stays}

- Sign-ins and API keys stay on the Hub. Machines that run Agents for it never receive them: their model requests go back to the Hub. Phones never receive them.
- The gateway listens only on this machine (`127.0.0.1`). The one exception is the pool-sharing port, while [Share subscriptions on the local network](#share) is on.
- Phones and laptops connect to the Hub over an encrypted channel that only a device you paired can open. A paired device can be revoked at once from **Devices**.

## The two privacy switches {#switches}

Two switches keep what leaves this machine in check, both off by default: **Mask secrets** in **Settings › Network & privacy**, and **Share subscriptions on the local network** in **Devices › Machines › Local network**.

### Mask secrets {#mask}

With it on, the Hub's gateway replaces the secrets in what it sends a model vendor with placeholders such as `{{GITHUB_TOKEN_k3v9x2mq}}`, and puts the real values back in the vendor's answer. The Agent and the tools it runs get the real values; the vendor only ever sees placeholders.

- What it recognises: vendors' API keys and tokens (`sk-…`, `ghp_…`, AWS, Google, Slack, GitLab, Stripe, Hugging Face), JWTs, private key blocks, `Bearer` headers, passwords in connection strings, and `KEY=VALUE` lines (`.env`, shell, YAML) whose name says secret and whose value looks random. A value recognised once is masked wherever it appears afterwards.
- Where: prompts, tool results and file contents, in all four protocols (Anthropic, OpenAI Chat, Responses, Gemini), streamed or not; also when an Agent's own Claude sign-in is passed through to Anthropic.
- The same value is always the same placeholder on one Hub (across restarts too), so vendors' prompt caches keep working. Images, base64 and fields a vendor needs back unchanged (ids, signatures, encrypted reasoning) are left alone.
- A request with nothing to mask is relayed untouched. A request masking cannot read is held back, never sent as written.
- The conversation's header line says how many were masked ("3 masked").
- Logs, diagnostics and conversation exports are always masked, whatever the switch says.

**What it protects against**: the vendor (and its logs or training data) seeing recognisable secrets in your prompts, tool output and files.

**What it does not**: secrets it does not recognise (passwords of no known shape, secrets written in words) still go out; the agent program and its tools see the real values; sessions that bypass Paddock's gateway are not masked; a placeholder the model rewrites (changes its case, say) cannot be put back.

### Share subscriptions on the local network {#share}

With it on, Paddock on other machines on the same local network can use this machine's pool.

- Only machines you add can: under **Add a machine**, **Show a code** gives a one-time code (good for 10 minutes, once); paste it on the other machine under **Devices › Machines › Local network › Use another machine's pool** and click **Join**. Pairing uses the same encrypted handshake as pairing a phone; afterwards every request is encrypted and authenticated as that machine. An unpaired machine gets nothing.
- While on, the Hub listens on its own port of the local network (the gateway's port + 4, 3539 by default) and Devices shows the address; off, it stops listening and connected machines are dropped at once.
- Credentials never leave this machine: the other machine sends model requests; this machine's gateway picks an account, calls the vendor and streams the answer back.
- Each machine is listed with what it used today and in all; it can be given daily request and token limits, and removed at any time (its next request is refused).
- On the borrowing machine, **Quotas** shows one more card, **From <machine>**. Routing uses its own subscriptions first and then that pool, or that pool first with **Before this machine's own**.
- There is no automatic discovery: joining is by code, which carries the address.
- Sharing a subscription beyond its owner may be against the provider's terms; the choice is yours.

**What it protects against**: unpaired devices on the network, removed machines and ordinary paired devices (phones) cannot use the pool; a borrowing machine never receives a key or token and cannot reach the Hub's other services (conversations, terminals, settings).

**What it does not**: a borrowing machine's prompts go to the vendor through this machine and count against your account; a paired machine can use the pool up to its limits until removed; the open port 3539 is visible on the network while sharing is on (though nothing is served without pairing).

## The log {#log}

Paddock keeps a log of what it did and what went wrong, on each machine, for 7 days and at most 20 MB (**Settings › Storage & diagnostics**: on, off, normal or detailed). It never holds prompts, replies, file contents or diffs. Keys, tokens, headers, proxy passwords and pairing secrets are removed from every line before it is written, emails are shortened, and your home folder is written as `~`. The routing log records which model and account served each request, never what was said.

## The diagnostics bundle {#diagnostics}

**Copy diagnostics…** in **Settings › Storage & diagnostics** (or `paddock doctor`) gathers, for a problem report:

- Paddock's version and what this machine is;
- the agent programs found and their versions, and the run defaults;
- the pool's vendors and accounts by state (no keys);
- the log's latest warnings and errors and its last 15 minutes;
- the last routing decisions;
- for one conversation (its **⋯ › Copy this conversation's diagnostics…**): the kinds and times of its events and its errors, never their contents.

It is at most 120,000 characters, redacted as the log is, and you see all of it before it is copied. Nothing is sent: you paste it where you choose.

**Report a problem…** (in **Settings › Storage & diagnostics › Feedback**, <kbd>⌘K</kbd> or the **Help** menu) shows what a report holds, a summary of this bundle without the log unless you tick it, and hands it to GitHub's issue form in your browser, a mail or the clipboard. Paddock sends nothing itself. See [Troubleshooting](troubleshooting#diagnostics).
