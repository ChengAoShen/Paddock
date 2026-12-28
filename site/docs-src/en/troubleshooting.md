# Troubleshooting

## Report a problem {#diagnostics}

**Report a problem…** is in **Settings › Storage & diagnostics › Feedback**, in the command palette (<kbd>⌘K</kbd>) and in the **Help** menu (**Report a Problem…**). It shows exactly what the report holds: Paddock's version, the system and a summary of the diagnostics, masked. The recent log goes in only when you tick **Attach the recent log**. Then:

- **Open on GitHub** opens GitHub's issue form in your browser with this filled in, for you to read, add what you did and what you saw, and submit.
- **Copy diagnostics** puts it on the clipboard.
- **Email** opens a mail to `help@paddock.ing` in your mail app.

Paddock sends nothing itself.

For more detail:

1. **Copy diagnostics…** in **Settings › Storage & diagnostics** copies the whole bundle. You see everything before it is copied; it holds no conversation, file contents or keys.
2. If the Hub is another machine, copy the Hub's diagnostics as well (the dialog offers **Get the Hub's diagnostics**).

**Detailed** under **Level** also records each request's route and each Agent's start and stop; turn it on, reproduce the problem, then copy. From a terminal: `paddock doctor` and `paddock logs --since 15m`.

## Common messages {#messages}

| You see | What to do |
|---|---|
| Out of allowance, back at 23:05 | Every account that serves this model is used up or resting. Wait (the Agent goes on by itself), add an account, or pick another model. |
| Hub offline | This device cannot reach the Hub. Is the Hub's computer on, on the same network, or is the relay on? Paddock keeps trying. |
| Hub online, pool not answering | The Hub's gateway is not running. Restart Paddock on the Hub. |
| Sign-in refused (on a Quotas card) | The vendor no longer accepts that sign-in. Sign in again. |
| This Hub's version has no rules yet | The Hub runs an older Paddock. Update it. |
| … did not accept your SSH keys | Enter the machine's password once: Paddock installs a key and does not save the password. |
| Still starting, a system prompt may be waiting; or the agent program did not start in time | See [Agents do not start while you are away](#mac-prompts). |
| … has not let Paddock open this folder | On macOS, allow Paddock in System Settings › Privacy & Security › Files and Folders on that machine, or pick another folder. |
| Camera is off for Paddock | Allow the camera for Paddock in the phone's settings, or paste the pairing link instead. |
| No team tools: it refuses MCP servers | That program fails when a conversation brings MCP servers (see [Agent programs](agents#limits)). |

## Agents do not start while you are away {#mac-prompts}

The first time an agent reads a removable or network disk, or files in Desktop, Documents or Downloads, macOS asks on that Mac's screen. Until someone clicks, the agent waits, and the prompt does not show on your phone or another computer. Only Macs do this.

- **To go on now**: click **Allow** on that Mac, or over Screen Sharing.
- **To avoid it**: on that Mac, turn on Paddock in **System Settings › Privacy & Security › Full Disk Access**. **Open System Settings** in **Devices › Phones** goes straight there. It lets Paddock and the agents it starts read every file on that Mac: whether to give it is your choice.

What you sent while a start failed is kept and shows over the composer. It is sent when the conversation starts again; you can remove it first.

## Things that surprise people {#surprises}

- **The window closed but Paddock still runs.** The red button hides the window, like <kbd>⌘W</kbd>; Paddock keeps running in the menu bar so your Agents and phone keep working. <kbd>⌘Q</kbd> quits, and asks first when Agents run or devices are connected.
- **A `/login` in Claude Code did not change the pool.** A program's own sign-in is in the pool only when its **Add to the pool** switch is on (see [Quotas](quotas#kinds)).
- **Replies through the pool arrive all at once.** Claude Code through the pool sends a whole message at a time.
- **A Kimi Code Agent that started alone and then joined a team has no team tools yet.** Kimi keeps the tools its conversation started with; a new conversation has them. (A lone Codex that joins a team is started again on its own conversation, with the line "Team tools connected"; Qwen Code and OpenCode have the team tools from the start.)
- **Claude Code ignores the SOCKS proxy.** Give it an `http://` proxy (see [Network proxy](proxy)).
- **An Agent on another machine stopped when the Hub did.** Agents elsewhere use the Hub's pool; they go on when it is back.
