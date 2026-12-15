// Package claudetui drives Claude Code's interactive mode as a person at a
// keyboard drives it: in a pseudo-terminal (Term), its prompt reached past
// the first-run screens (Driver.Ready), each message pasted into it and
// sent (Driver.Send). Both of Paddock's uses of Claude Code's interactive
// mode build on it: the gateway's Claude bridge (internal/claudebridge),
// where Claude Code is a model source, and the direct sessions' driver
// (internal/native/claude), where it works in the person's folder.
//
// Anthropic counts a request by its entrypoint: the interactive mode's
// "cli", where -p's is "sdk-cli", which public measurements show using the
// plan's 5-hour and weekly limits about 1.5 to 2.9 times faster per token
// (anthropics/claude-code#97074). Paddock runs the real interactive mode;
// it never sets CLAUDE_CODE_ENTRYPOINT or otherwise relabels a request.
//
// Ported from magpie's claude-tui-helper and internal/tuidrive
// (github.com/yetone/magpie, MIT), cut down and run in-process.
package claudetui
