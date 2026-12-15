# Command line

The `paddock` program does everything the app does, from a terminal: it is what runs on a server without a screen, and what a Hub puts on the machines it adds. Get it from [Install](install#cli). `paddock help` lists the commands, `paddock help <command>` (or `paddock <command> --help`) shows one. `paddock` with no command only prints the help; it starts nothing.

The commands come in four groups: Hub, Work, Setup and Other.

## Hub {#hub}

Run this machine's Hub, pair devices, add machines.

| Command | What it does |
|---|---|
| `paddock hub start [--only gateway\|agents\|devices] [--force]` | Run the whole Hub in this process: the model gateway (:3535), the agent service (:3536, machines dial in on :3538) and the Hub for paired devices (:3537). `--only` runs one part (`agents` also takes `--detach`). It prints the data folder and the ports. It refuses when the app or another Hub already runs on this data folder; `--force` starts anyway |
| `paddock hub stop` | Stop the Hub services started from the command line (not the app's) |
| `paddock hub status [--json]` | Who runs the Hub on this data folder, and what serves on its ports |
| `paddock hub join HUB[:PORT] CODE [--name N] [--detach]` | On a machine you add: join a Hub with an invite code and run its Agents |
| `paddock hub connect 'paddock://pair?o=…'` | Pair this machine with a Hub as a device (`--name`, `--platform`, `--via lan\|direct\|relay`) |
| `paddock hub hubs [--json]` | The Hubs this machine is paired with |
| `paddock devices [--json]` | Phones, laptops and machines |
| `paddock devices pair [--perm view\|approve\|full] [--name N] [--ttl 10m]` | Show a code to pair a phone or laptop. It needs a running Hub (`paddock hub start`, or the app). `--remote [--hub ID]` pairs from a machine that is paired with a Hub |
| `paddock devices phones [list\|revoke\|remove ID\|perm ID LEVEL\|rename ID NAME]` | List or change the paired phones and laptops |
| `paddock devices machines [list\|show NAME\|add ssh HOST\|invite [NAME]\|remove NAME\|logs NAME\|reconnect NAME]` | The machines that run Agents for this Hub. `invite` gives a one-time code for `paddock hub join` |
| `paddock update [--check]` | Update this program, checked with Paddock's release key, and restart its services |
| `paddock doctor [--session ID]` | Print this machine's diagnostics for a problem report: see [Troubleshooting](troubleshooting#diagnostics) |
| `paddock logs [--since 15m] [--level …] [--follow]` | Print Paddock's log on this machine; `logs setting on\|off\|normal\|verbose` |

A Hub on a server without a screen:

```
paddock hub start &
paddock devices pair --perm full
```

## Work {#work}

Most of these talk to the agent service, so it must be running (the app runs it, or `paddock hub start`).

| Command | What it does |
|---|---|
| `paddock run [--agent ID] [--dir D] [--worktree] [--model M] [--mode MODE] [--image F] "prompt"` | Run an Agent conversation in this terminal; with no prompt, an interactive one. It runs on the agent service when there is one, so the conversation outlives the terminal |
| `paddock conversations [list]` | List the conversations |
| `paddock conversations attach SESSION [--shell] [--readonly] [--hub ID]` | Attach this terminal to a conversation's terminal (`--shell` for a shell in its folder). Ctrl-] detaches |
| `paddock conversations goal set SESSION [--check CMD] [--rounds N] "goal"` | Give a conversation a goal; also `pause`, `resume`, `stop`, `show` |
| `paddock conversations review SESSION [--what uncommitted\|branch\|commit] [--by WHO]` | Have its changes reviewed: by itself, the advisor, another conversation, or `agent:model` |
| `paddock team start\|list\|show\|messages\|watch` | Start and follow teams: `start --template single\|lead_workers\|versions --lead claude --worker codex:MODEL "task"`. `--quotas` sends the Agents through the quota pool |
| `paddock rules [list\|add\|remove\|run\|enable\|disable\|runs]` | Rules: `add --when schedule\|git\|github\|files\|webhook\|watch\|done …` |
| `paddock workflows [list\|start\|runs\|show\|stop\|pause\|resume]` | Start and follow workflows: goals and pipelines |

An example rule:

```
paddock rules add --when schedule --cron "0 9 * * 1-5" "Run the tests and fix what fails."
```

### For Agents without MCP {#no-mcp}

A program in a Paddock conversation that cannot use MCP servers does what the `paddock` MCP tools do with three commands:

| Command | What it does |
|---|---|
| `paddock team send [--attach FILE]… TO "text"` | A message to a teammate (name or session id), everyone (`"*"`) or the person (`"you"`) |
| `paddock team report --status done\|failed\|stuck\|working [--task ID] [--file F]… [--deliverable F]… "summary"` | Report on a task to whoever gave it |
| `paddock team delegate [--to NAME] [--agent A] [--model M] [--name ROLE] "task"` | Give a task to a teammate or a new Agent |

They read `PADDOCK_AGENTD`, `PADDOCK_SESSION` and `PADDOCK_BUS_TOKEN` from the conversation's environment. The Hub puts them there for every Agent (not for side questions, advisors or Bots), and `paddock` must be on the Agent's PATH. Conversations on other machines do not get them yet.

## Setup {#setup}

| Command | What it does |
|---|---|
| `paddock agents [list]` | The agent programs found, their versions and wiring; `agents install AGENT [--via npm\|brew\|script\|winget]` |
| `paddock agents use AGENT MODEL\|group/NAME` | Point a program at the pool (`--direct` for its own sign-in) |
| `paddock agents restore AGENT` | Put a program's own settings back |
| `paddock agents defaults [AGENT [MODEL] [--mode M] [--effort E]]` | A program's defaults for new conversations; `AGENT --clear` removes them |
| `paddock agents profiles [list\|save\|use\|show\|remove]` | Named sets of program and model choices |
| `paddock agents env AGENT [MODEL]` | Print the settings that point that program at the gateway |
| `paddock accounts [list]` | The accounts found and their state |
| `paddock accounts models` | The models every provider serves |
| `paddock accounts vendors` | The built-in vendors and their plans |
| `paddock accounts routing export\|import\|undo` | Groups, failover, account order and aliases (no accounts or keys) |
| `paddock quotas [--refresh]` | Plan windows, balances, tokens and cost at list prices |
| `paddock quotas warmup [--yes]` | Start every subscription's window now (Claude, Codex). It spends a little of each, so it asks first |
| `paddock library` | `list`, `init`, `sync`, `import mcp …`, `import skill …`, `update`, `remove` |
| `paddock extensions` | The catalog: `list`, `search WORDS`, `install ID [--skill a,b] [--secret K=V] [--param k=v]`, `update ID`, `remove ID`, `source [URL\|default]` |

## Other {#other}

| Command | What it does |
|---|---|
| `paddock version` | Print the version |
| `paddock help [COMMAND]` | Print help for a command |

## For scripts {#scripts}

Every command that lists or shows something takes `--json`. Exit codes: 0 when it worked, 1 when it failed, 2 for a usage error. Only `hub start` and `hub join` write the log file or move the data folder; the other commands only read. `PADDOCK_HOME` names another data folder (default `~/.paddock`).

## Old names {#old-names}

The old names still work. The service names (`gateway`, `serve`, `agentd`, bare `hub`, `hub --all`) are kept for good and only note the new name in the log. The others print one line on stderr and go in 0.0.24. `rm`, `delete` and `ls` are still accepted for `remove` and `list`.

| Old | Now |
|---|---|
| `paddock` (no command) | prints the help |
| `hub --all` | `hub start` |
| `gateway`, `serve` | `hub start --only gateway` |
| `agentd [--detach]` | `hub start --only agents [--detach]` |
| `hub` | `hub start --only devices` |
| `join URL` | `hub connect URL` |
| `node join HUB CODE` | `hub join HUB CODE` |
| `remote hubs` | `hub hubs` |
| `pair` | `devices pair` |
| `devices list\|revoke\|rm\|perm\|rename` | `devices phones …` |
| `node add\|invite\|list\|status\|remove\|logs\|reconnect` | `devices machines add\|invite\|list\|show\|remove\|logs\|reconnect` |
| `models`, `presets`, `routing` | `accounts models`, `accounts vendors`, `accounts routing` |
| `usage`, `warmup` | `quotas`, `quotas warmup` |
| `use`, `restore`, `default`, `profile`, `env` | `agents use`, `agents restore`, `agents defaults`, `agents profiles`, `agents env` |
| `run --list` | `agents` |
| `sessions` | `conversations` |
| `term`, `goal`, `review` | `conversations attach`, `conversations goal`, `conversations review` |
| `rule`, `workflow` | `rules`, `workflows` |
| `team start --pool` | `team start --quotas` |
| `diagnose` | `doctor` |
