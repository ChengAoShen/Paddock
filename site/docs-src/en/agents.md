# Agent programs

Paddock drives other vendors' coding agents. **Agent programs** lists the ones on each machine, installs the common ones, and sets how each starts.

## Install and set up {#setup}

- A program you install shows up by itself. **Install** puts a missing one on the machine (through npm, Homebrew, its own script or winget).
- **Set up** points a program at the pool: Paddock changes the program's own settings to use the gateway, and keeps a copy of each file it changes. **Revert** puts them back. Wired programs list every model of the pool in their own model menu.
- Each program can instead use its **own sign-in**, straight to its vendor, without the pool.
- **Defaults** per program: the model it starts with, its mode, reasoning effort and a few of its own settings (when to compact, allowed tools, extra instructions…).

## What each program can do in Paddock {#table}

Each row is what Paddock saw the program do when it ran it against a test model service, at the version in **Checked**; not what its documentation says. The columns: it **runs here** as a Paddock conversation; it **asks first** in Ask before changes; its changes show as **diffs**; it **switches model** within the conversation; it gets the **team tools**; the **library**'s MCP servers and skills reach it; and Paddock can point its own settings at the **pool**.

"Not run in Paddock yet" means it was never opened as a Paddock conversation: either it was not run (Antigravity CLI and Gemini CLI are not run on real accounts), or it cannot be one.

{{agents-table}}

This table is made from the same records in Paddock's code as the repository's own docs, so it changes when they do.

## Only Claude Code and Codex start on any model {#any-model}

Claude Code and Codex run either through their ACP adapters or through Paddock's own drivers, and they are the only programs that can start on any model in the pool, Claude's or another vendor's. The others run the models written into their settings when they were set up.

## Why some cannot {#limits}

- **Goose**, **Hermes Agent**, **Codewhale**: their changes do not come as diffs.
- **Pi** has no MCP, so no team tools and no library servers. Paddock gives it an extension that asks before writing, editing or running a command, in Paddock's conversations only.
- **Codewhale** fails when a conversation brings MCP servers, so it gets none (no team tools, no browser).
- **Crush** has no ACP: Paddock wires it to the pool and syncs the library, and you use it in its own window. The same goes for **OpenClaw** (its ACP goes through its own gateway), **Factory Droid** and **Qoder CLI** (they need their own account's sign-in).
- **Kimi Code** writes files without asking in a git workspace by default; Paddock adds ask rules for Write and Edit to its own settings so it asks. Those rules apply in your terminal too.

## Tools Paddock gives {#tools}

Every conversation has Paddock's `paddock` tool server. A single Agent gets the tools that need no teammate (`present` to hand you a file, image generation and vision); in a team it also gets the team tools (send a message, read the inbox, delegate, report, consult, share). Programs that do not search the web themselves get `web_search` and `web_fetch`. With **Let agents use this browser** on (on the **Browser** page), new conversations on that machine also get browser tools: a browser of their own, apart from your everyday one, where you sign in once and they reuse it. It needs Node.js.
