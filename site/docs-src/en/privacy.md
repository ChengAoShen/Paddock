# Privacy and security

Paddock runs on your own machines. It has no account to sign up for and sends no statistics, telemetry or crash reports. The full policy is on the [privacy page](/privacy/).

## What leaves your machines {#leaves}

- **Requests to the vendors you use.** The agent programs and the pool send your prompts and code to the model vendors you signed in to or added a key for, under those vendors' own terms. Nowhere else.
- **The relay, if it is on.** When a phone or laptop is not on the Hub's network, their traffic passes through `relay.paddock.ing`, end-to-end encrypted: the relay forwards what it cannot read. Turn it off in **Settings › Phones & remote**.
- **Notifications, if you allow them.** A short note ("an Agent needs your approval") goes from the Hub through the relay to Apple's or Google's push service. Its title and text are not encrypted on that path.
- **Updates.** The app and the command-line program ask Paddock's download mirror (`dl.paddock.ing`), or GitHub when it does not answer, whether there is a new version, and check every download's signature.
- **What you set up.** GitHub, when a rule watches pull requests or CI; npm, PyPI or Docker when an MCP server or a program you install comes from there.

## What stays {#stays}

- Sign-ins and API keys stay on the Hub. Machines that run Agents for it never receive them: their model requests go back to the Hub. Phones never receive them.
- The gateway listens only on this machine (`127.0.0.1`).
- Phones and laptops connect to the Hub over an encrypted channel that only a device you paired can open. A paired device can be revoked at once from **Devices**.

## The log {#log}

Paddock keeps a log of what it did and what went wrong, on each machine, for 7 days and at most 20 MB (**Settings › Diagnostics**: on, off, normal or detailed). It never holds prompts, replies, file contents or diffs. Keys, tokens, headers, proxy passwords and pairing secrets are removed from every line before it is written, emails are shortened, and your home folder is written as `~`. The routing log records which model and account served each request, never what was said.

## The diagnostics bundle {#diagnostics}

**Copy diagnostics…** in **Settings › Diagnostics** (or `paddock diagnose`) gathers, for a problem report:

- Paddock's version and what this machine is;
- the agent programs found and their versions, and the run defaults;
- the pool's vendors and accounts by state (no keys);
- the log's latest warnings and errors and its last 15 minutes;
- the last routing decisions;
- for one conversation (its **⋯ › Copy this conversation's diagnostics…**): the kinds and times of its events and its errors, never their contents.

It is at most 120,000 characters, redacted as the log is, and you see all of it before it is copied. Nothing is sent: you paste it where you choose.
