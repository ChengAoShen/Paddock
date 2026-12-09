# Plan

What is ahead, and only that. What Paddock is and how it works is in [CONCEPTS.md](CONCEPTS.md) and the pages it links. The order is the owner's to set.

## Releases

- **v0.1.0** is the publicity release. It needs the iOS app on the App Store.
- iOS builds go to App Store review only when the owner decides.

## Devices and the Hub

- The Hub tells each paired device the relay's current address when it connects, and the device keeps it. Today a device keeps the address from its pairing offer, so a change of the relay's domain (not just its implementation) would need every device paired again.
- A standby Hub that takes over when the Hub is down. Until then, agents on other machines that use the Hub's pool stop while it is down.

## Conversations and review

- Comments on single lines of a diff, sent to an agent in one go.
- Checkpoint preview: see what a checkpoint holds before going back to it.
- Markdown tables that scroll sideways: needs a hook in MyGo's table.

## Agent programs

From running each program through Paddock (see [AGENTS.md](AGENTS.md)):

- Factory Droid asks "Sign in to Factory" as a question with no choices; the conversation waits for ever. It should end with a plain "needs its own sign-in".
- A task delegated with a model other than the one the target program is wired to runs on the wired model, and the result names the requested one.
- Copilot CLI reports a cancelled turn's usage as the conversation's running total, and Paddock counts it.
- Qwen Code sends two background requests a turn (memory, next-line suggestion) that Paddock never shows: turn them off in its wiring.
- Hermes Agent does not see the team tools (its MCP runtime fails), and Paddock has no place to write MCP servers into its config.
- Codex through its ACP adapter, in *Ask before changes*, may answer that the workspace is read-only instead of asking. Paddock's own Codex driver asks.
- Later: Claude Code's built-in advisor, beside Paddock's.

## Phone

Left from the 0.0.6 phone check and not looked at since:

- Large titles never collapse (toolkit).
- Android ignores the system font scale and keeps old tab-bar colours after a theme switch (toolkit).
- The scanner keeps "camera is off" after the permission is granted, until reopened.
- The composer is squeezed when Resume and Queue show.
- An empty real Board gives no next step; Android's onboarding has no pairing step.
- iPad is the phone layout in a centred column.
- PDFs cannot be viewed on the phone.

## Not planned

- Previewing HTML inside a conversation (the owner decided against it).
