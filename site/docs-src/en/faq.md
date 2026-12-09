# FAQ

## Is Paddock free? {#free}

Yes. It is open source under the MIT license. You pay only your model vendors, as you would without Paddock.

## Do I need a Paddock account? {#account}

No. There is nothing to sign up for. You sign in to your model vendors, or let the agent programs use their own sign-ins.

## Does Paddock replace Claude Code or Codex? {#replace}

No. Paddock runs them. What a program does by itself (its goals, its review command, its sub-agents, its web search) Paddock passes through and shows. Paddock adds what crosses programs: teams, the pool, hand-offs and your devices.

## Which agent programs work? {#programs}

Claude Code, Codex, OpenCode, Qwen Code, Kimi Code, GitHub Copilot CLI, Goose, Pi, Hermes Agent and Codewhale run as Paddock conversations; others can use the pool in their own window. See the table on [Agent programs](agents#table).

## Is using several accounts in one pool allowed? {#terms}

That depends on each vendor's terms. Some coding plans say they may only be used interactively in supported coding tools. Paddock forwards the Agents' interactive requests, but whether rotating accounts suits your plans is yours to check.

## Can I use only my own Claude Code or Codex login? {#own}

Yes. Turn on **Add to the pool** for that sign-in on **Subscriptions**, or set the program to use its own sign-in on **Agent programs**: it then talks to its vendor directly, without the pool.

## What happens when my computer sleeps? {#sleep}

Agents on it pause with it. Rules run on the Hub, so the Hub's machine has to be awake for them. A machine that runs Agents for the Hub keeps them running when your laptop is closed.

## Do I need the relay? {#relay}

Only to reach the Hub from another network. On the same network, or over a private network such as Tailscale, devices connect directly. See [Phone](phone#relay).

## Can I try it without installing anything? {#demo}

Yes: the [live demo](/#manage) on the home page runs the real app on a sample workspace in your browser. Nothing leaves the page.

## Where do I report a bug or ask for something? {#bugs}

[GitHub Issues](https://github.com/ChengAoShen/Paddock/issues), with the diagnostics from [Troubleshooting](troubleshooting#diagnostics). News is on [X](https://x.com/Paddock_ADE).
