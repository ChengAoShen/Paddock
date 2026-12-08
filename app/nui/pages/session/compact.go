package session

import (
	"context"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// ── Compact now ─────────────────────────────────────────────

// canCompact reports whether the session's agent can be told to compact
// its conversation now, and why not: it is told with its own command
// (compact, compress or summarize, as client.CompactCommand finds it;
// /compact, which Paddock's Codex driver turns into thread/compact/start),
// so an agent that lists none cannot. Paddock's built-in drivers always
// take it, though they list their commands only once a turn has run.
func canCompact(d *client.SessionDetail) (bool, string) {
	switch d.Agent.Status {
	case client.StatusStopped, client.StatusError, client.StatusDone, client.StatusQueued:
		return false, nui.T("The session is not running")
	}
	if d.Agent.Driver == "native" && (d.Agent.Program == "claude" || d.Agent.Program == "codex") {
		return true, ""
	}
	if client.CompactCommand(d.Commands) != "" {
		return true, ""
	}
	return false, nui.T("This agent has no compact command")
}

// compactNow sends the agent its compact command; during a turn it waits
// in the queue like any message.
func compactNow(p *nui.Page, d *client.SessionDetail) {
	id, cmd := d.Agent.ID, client.CompactCommand(d.Commands)
	if cmd == "" {
		cmd = "compact" // a built-in driver that has not listed its commands yet
	}
	p.App.Do(func(ctx context.Context, s client.Source) error {
		return s.Prompt(ctx, id, client.PromptInput{Text: "/" + cmd})
	}, func() { p.App.Reload("session:" + id) })
}

// compactButton is "Compact now" beside the context meter: shown where
// the meter is once half the window is used (before that it is a line of
// the header's menu, not a button taking the header's room), disabled
// with the reason when the agent cannot.
func compactButton(c *ui.Context, p *nui.Page, d *client.SessionDetail, w *client.Workspace) {
	if d.Agent.ContextSize <= 0 || p.Phone || !nui.Can(w, "full") || d.Agent.ContextUsed*2 < d.Agent.ContextSize {
		return
	}
	k := nui.Tok(c)
	ok, why := canCompact(d)
	tip := nui.T("Summarize the conversation so far to free up context")
	if !ok {
		tip = why
	}
	b := ui.ButtonBase(c).Height(18).Padding(0, 6).Radius(9).Border(1, k.Hairline).TextColor(k.Text3).Shrink(0).
		Disabled(!ok).Label(nui.T("Compact now")).Tooltip(tip)
	if ok && b.Hovered() {
		b.Background(k.Hover).TextColor(k.Text)
	}
	b.Children(func() {
		ui.Text(c, nui.T("Compact now")).FontSize(nui.FS2xs).SingleLine()
	})
	if ok && b.Clicked() {
		compactNow(p, d)
	}
}
