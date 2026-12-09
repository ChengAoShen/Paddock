# Command line

The `paddock` program does everything the app does, from a terminal: it is what runs on a server without a screen, and what a Hub puts on the machines it adds. Get it from [Install](install#cli). `paddock help` lists the commands, `paddock help <command>` shows one.

> `paddock` with no command starts a model gateway. On a computer where the app already runs, use the commands below instead.

## Work {#work}

| Command | What it does |
|---|---|
| `paddock team start\|list\|show\|messages\|watch` | Start and follow teams: `start --template single\|lead_workers\|versions --lead claude --worker codex:MODEL "task"` |
| `paddock run --agent ID "prompt"` | Run one Agent session (`--dir`, `--worktree`, `--model`, `--image`) |
| `paddock sessions` | List the conversations |
| `paddock goal set SESSION [--check CMD] [--rounds N] "goal"` | Give a conversation a goal; `pause`, `resume`, `stop`, `show` |
| `paddock review SESSION [--what uncommitted\|branch\|commit] [--by WHO]` | Have its changes reviewed: by itself, the advisor, another conversation, or `agent:model` |
| `paddock rule list\|add\|rm\|run\|enable\|disable\|runs` | Rules: `add --when schedule\|git\|github\|files\|webhook\|watch\|done …` |
| `paddock term SESSION` | Attach this terminal to a conversation's terminal (`--shell` for a shell) |

An example rule:

```
paddock rule add --when schedule --cron "0 9 * * 1-5" "Run the tests and fix what fails."
```

## Agent programs and the library {#setup}

| Command | What it does |
|---|---|
| `paddock agents` | The agent programs found; `agents install AGENT [--via npm\|brew\|script\|winget]` |
| `paddock use AGENT MODEL\|group/NAME` | Point a program at the pool (`--direct` for its own sign-in) |
| `paddock restore AGENT` | Put a program's own settings back |
| `paddock default AGENT [MODEL] [--mode M] [--effort E]` | A program's defaults for new conversations |
| `paddock library` | `list`, `sync`, `import mcp …`, `import skill …`, `update`, `remove` |
| `paddock extensions` | The catalog: `list`, `search WORDS`, `install ID [--skill a,b] [--secret K=V] [--param k=v]`, `update ID`, `remove ID`, `source [URL\|default]` |
| `paddock profile list\|save\|use\|show\|delete` | Named sets of program and model choices |

## The pool {#pool}

| Command | What it does |
|---|---|
| `paddock accounts` | The accounts found and their state |
| `paddock usage [--refresh]` | Plan windows, balances, tokens and cost at list prices |
| `paddock models` | The models every provider serves |
| `paddock presets` | The built-in vendors and their plans |
| `paddock routing export\|import\|undo` | Groups, failover, account order and aliases (no accounts or keys) |
| `paddock env claude [MODEL]` or `env codex` | Print the settings that point that program at the gateway |
| `paddock warmup` | Start every subscription's window now (Claude, Codex) |

## Machines and devices {#network}

| Command | What it does |
|---|---|
| `paddock gateway` | Serve the model gateway |
| `paddock agentd [--detach]` | Serve the agent service |
| `paddock hub` | Serve paired phones and laptops (local network and relay) |
| `paddock pair [--perm view\|approve\|full]` | Show a code to pair a phone or laptop |
| `paddock devices [revoke\|rm\|perm\|rename]` | List or change paired devices |
| `paddock join 'paddock://…'` | Pair this machine with a Hub |
| `paddock node add ssh HOST\|invite\|join HUB CODE\|list\|status\|remove\|logs\|reconnect` | Machines that run Agents for this Hub |
| `paddock remote URL` | Call a paired Hub's API |

## Upkeep {#upkeep}

| Command | What it does |
|---|---|
| `paddock version` | Print the version |
| `paddock update [--check]` | Update this program, checked with Paddock's release key, and restart its services |
| `paddock logs [--since 15m] [--level …] [--follow]` | Print Paddock's log on this machine; `logs setting on\|off\|normal\|verbose` |
| `paddock diagnose [--session ID]` | Print this machine's diagnostics for a problem report: see [Troubleshooting](troubleshooting#diagnostics) |

Most work commands talk to the agent service, so it must be running (the app runs it for you).
