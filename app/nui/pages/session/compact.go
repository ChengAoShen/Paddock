package session

import (
	"cmp"
	"context"

	s "github.com/egoist/mygo/style"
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
		return false, nui.T("The conversation is not running")
	}
	if d.Agent.Driver == "native" && (d.Agent.Program == "claude" || d.Agent.Program == "codex") {
		return true, ""
	}
	if client.CompactCommand(d.Commands) != "" {
		return true, ""
	}
	return false, nui.T("This agent has no compact command")
}

// compactNow sends the agent its compact command; during a turn it waits in
// the queue like any message.
func (cv *convo) compactNow() {
	cmd := cmp.Or(client.CompactCommand(cv.d().Commands), "compact") // a built-in driver that has not listed its commands yet
	cv.do(func(ctx context.Context, src client.Source) error {
		return src.Prompt(ctx, cv.id, client.PromptInput{Text: "/" + cmd})
	})
}

// compactButton is "Compact now" beside the context meter: shown where the
// meter is once 80% of the window is used (before that it does not take the
// header's room; /compact does it any time), disabled with the reason when
// the agent cannot.
func (cv *convo) compactButton() {
	if !cv.full {
		return
	}
	k := nui.Tok()
	can := func() bool { ok, _ := canCompact(cv.d()); return ok }
	ui.Show(func() bool { a := cv.ag.Get(); return a.ContextSize > 0 && a.ContextUsed*10 >= a.ContextSize*8 }, func() {
		ui.ButtonBase().Style(s.Height(18), s.Padding(0, 6), s.Radius(9), s.BorderWidth(1), s.BorderColor(k.Hairline), s.TextColor(k.Text3), s.NoShrink(true), s.Hover(s.Background(k.Hover), s.TextColor(k.Text))).
			Disabled(func() bool { return !can() }).Label(nui.T("Compact now")).Tooltip(func() string {
			if ok, why := canCompact(cv.d()); !ok {
				return why
			}
			return nui.T("Summarize to free up context")
		}).OnClick(cv.compactNow).Children(func() {
			ui.Text(nui.T("Compact now")).Style(s.FontSize(nui.FS2xs), s.SingleLine(true))
		})
	})
}
