package session

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// While the agent works, the composer's bottom row says so, small and
// quiet, between its pills and its button: a pulsing dot and "Working for
// 4 min 42 s · Running go test", cut to the room there; the whole line is
// its tooltip. The round button is Stop then (while the draft is empty).
// No bar of its own lies between the conversation and the composer.

// turnRuns: the agent has a turn (not only a background task going on).
func turnRuns(d *client.SessionDetail) bool {
	return d.Busy || d.Agent.Status == client.StatusRunning
}

// bgTask is the first background task that runs, when there is one.
func bgTask(d *client.SessionDetail) (client.BackgroundTask, bool) {
	for _, t := range d.Tasks {
		if t.Running() {
			return t, true
		}
	}
	return client.BackgroundTask{}, false
}

// bgRuns: the turn is over but a background task still runs (the agent
// reads Idle then, and wakes when the last one ends).
func bgRuns(d *client.SessionDetail) bool {
	_, ok := bgTask(d)
	return !turnRuns(d) && ok
}

// bgText is the working line while only a background task runs.
func bgText(d *client.SessionDetail) string {
	text := nui.T("Running in the background")
	if t, ok := bgTask(d); ok {
		title := strings.TrimSpace(cmp.Or(t.Title, t.Command))
		title, _, _ = strings.Cut(title, "\n")
		if title != "" {
			text += " · " + title
		}
	}
	return text
}

// composerWork is the working line in the composer's row; it takes the
// row's spare room (it is the row's spacer). On a phone the row has no
// room for words beside its pills: the pulsing dot alone (the line is its
// label), the round Stop beside it.
func composerWork(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail) {
	k := nui.Tok(c)
	items := d.Items
	now := c.Now()
	running := turnRuns(d)
	// forms are the line's forms at a moment, longest first: the line's
	// time moves as a drawing (nui.TickText), one repaint a second, not
	// as builds of the whole conversation.
	forms := func(now time.Time) []string {
		if !running {
			return []string{bgText(d), nui.T("Running in the background")}
		}
		return append([]string{workText(st.dir, st.home, items, now)}, workShort(items, now)...)
	}
	all := forms(now)
	text := all[0]
	col := k.Text3
	if retryText(items, now) != "" {
		col = k.OrangeFG
	}
	// Basis 0: the line takes only the room the pills leave.
	box := ui.Row(c).Gap(6).AlignItems(ui.Center).Justify(ui.End)
	if p.Phone {
		box.Shrink(0).Label(text) // the dot (and Stop) at their own width
	} else {
		// The label is the whole line, whatever form shows (workFit).
		box.MinWidth(0).Basis(0).Grow(1).Shrink(1).Label(text)
	}
	// A narrow row (a column of three) cuts the line to a shorter form
	// that fits whole, "52 s" at the least, never to "Work…": the line
	// is the one place that says the agent works (SPEC §4).
	form, noDot := 0, false
	if b := box.LayoutBounds(); b.W > 0 && !p.Phone {
		wide := func(s string) float32 {
			w, _ := c.MeasureText(0, ui.Span{Text: s, Size: nui.FSXs})
			return w
		}
		shown := workFit(all, b.W-12, wide)
		form = slices.Index(all, shown)
		if last := all[len(all)-1]; shown == last && wide(last) > b.W-12 {
			// Room for the clock alone: the dot gives its place up, the
			// time is the one thing the line must say.
			noDot = wide(last) <= b.W
		}
	}
	box.Children(func() {
		line := ui.Row(c).Gap(6).AlignItems(ui.Center).Tooltip(text)
		if !p.Phone {
			line.MinWidth(0).Shrink(1)
		}
		// A phone's row with a draft has Stop here and no room to spare:
		// Stop says the agent works.
		line.Hidden(p.Phone && !st.comp.empty()).Children(func() {
			dot := k.Accent
			if col == k.OrangeFG {
				dot = k.Orange
			}
			if !noDot {
				nui.PulseDot(c, 6, dot, 0.35, 1400*time.Millisecond)
			}
			if !p.Phone {
				nui.TickText(c, nui.FSXs, col, "", func(now time.Time) (string, time.Duration) {
					fs := forms(now)
					return fs[min(form, len(fs)-1)], workTick(items, running, now)
				})
			}
		})
		if p.Phone {
			smallStop(c, p, st, d)
		}
	})
	if !p.Phone {
		// Beside the line, not in it: the line shrinks to nothing, Stop
		// keeps its width (in the line it lay over Queue).
		smallStop(c, p, st, d)
	}
}

// workTick is how long until the working line's time changes: the turn's
// next second (and a retry's countdown with it); 0 when it shows no time.
func workTick(items []client.Item, running bool, now time.Time) time.Duration {
	t := turnStart(items)
	if !running || t.IsZero() {
		return 0
	}
	return nui.NextSecond(t, now)
}

// workShort are the working line's shorter forms, longest first:
// "Working for 52 s", then "52 s" (workFit).
func workShort(items []client.Item, now time.Time) []string {
	t := turnStart(items)
	if t.IsZero() || !now.After(t) {
		return []string{nui.T("Working…")}
	}
	span := spanText(now.Sub(t))
	return []string{nui.T("Working for {0}", span), span, clockSpan(now.Sub(t))}
}

// clockSpan is d as a clock, "41:12" or "1:02:03": the shortest form of
// how long the agent has worked, the same in every language, for a
// column with room for no more (the label and tooltip keep the words).
func clockSpan(d time.Duration) string {
	s := int(d.Seconds())
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// workFit is the first of forms that fits room whole; the last when none
// does (cut by the row then).
func workFit(forms []string, room float32, width func(string) float32) string {
	for _, f := range forms {
		if width(f) <= room {
			return f
		}
	}
	return forms[len(forms)-1]
}

// smallStop is Stop while a draft waits: the round button is Send (Queue)
// then, and Stop a small one before it.
func smallStop(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail) {
	if st.comp.empty() {
		return
	}
	b := nui.IconBtn(c, "stop", nui.T("Stop"), 13).Shrink(0)
	if p.Phone {
		b.MarginRight(4)
	} else {
		b.Tooltip(nui.T("Stop") + " (Esc)")
	}
	if b.Clicked() {
		control(p, d.Agent.ID, "cancel")
	}
}

// stopBtn is the composer's round Stop while the agent works and nothing
// is typed (Esc does the same). Send turns into it under the pointer: a
// second click before the pointer leaves (a double click) does not stop
// the turn.
func stopBtn(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail) {
	b := roundBtn(c, "stop", nui.T("Stop"), false)
	if !p.Phone {
		b.Tooltip(nui.T("Stop") + " (Esc)")
	}
	if b.Clicked() && !st.comp.stopHold {
		control(p, d.Agent.ID, "cancel")
	}
	if !b.Hovered() {
		st.comp.stopHold = false
	}
}

// composerShown tells whether the conversation has its composer: not on
// a hand-off's history, nor on a device that only views or approves.
// Without it the dock keeps the working line and the queue.
func composerShown(d *client.SessionDetail, w *client.Workspace) bool {
	return !nui.IsHistory(d.Agent) && nui.Can(w, "full") && d.Agent.Role != client.RoleSubagent
}

// queueOnComposer is the queue tray on the composer's top edge: as wide,
// its top corners rounded, its bottom the composer's top.
func queueOnComposer(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail) {
	k := nui.Tok(c)
	kit.Fill(ui.Column(c).FillWidth().MaxWidth(760), k.GlassBG, 16, 16, 0, 0).Border(1, k.GlassBorder).
		MarginBottom(-1).Padding(2, 0).Label(nui.T("Queued")).Children(func() { queueLines(c, p, st, d, true) })
}

// workFallback is the working line where there is no composer to hold
// it: a strip of its own, with no Stop (sending and stopping need full
// permission).
func workFallback(c *ui.Context, st *state, d *client.SessionDetail) {
	k := nui.Tok(c)
	running := turnRuns(d)
	at := func(now time.Time) (string, time.Duration) {
		if !running {
			return bgText(d), 0
		}
		return workText(st.dir, st.home, d.Items, now), workTick(d.Items, true, now)
	}
	text, _ := at(c.Now())
	stripBox(c).Label(nui.T("Work")).Children(func() {
		stripRow(c).Children(func() {
			nui.PulseDot(c, 7, k.Accent, 0.35, 1400*time.Millisecond)
			nui.TickText(c, nui.FSSm, k.Text2, "", at).Tooltip(text)
		})
	})
}
