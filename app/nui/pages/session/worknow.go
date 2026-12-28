package session

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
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

// workTick is how long until the working line's time changes: the turn's
// next second (and a retry's countdown with it); 0 when it shows no time.
func workTick(d *client.SessionDetail, now time.Time) time.Duration {
	t := turnStart(d.Items)
	if !turnRuns(d) || t.IsZero() {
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

// composerWork is the working line in the composer's row; it takes the row's
// spare room (it is the row's spacer).
func (cv *convo) composerWork() {
	k, c := nui.Tok(), ui.Current()
	cp := cv.st.comp
	// forms are the line's forms at a moment, longest first: the line's time
	// moves as a drawing (nui.TickText), one repaint a second, not as builds.
	forms := func(now time.Time) []string {
		d := cv.d()
		if !turnRuns(d) {
			return []string{bgText(d), nui.T("Running in the background")}
		}
		if cv.st.stopping.Get() {
			return []string{nui.T("Stopping…")}
		}
		return append([]string{workText(cv.dir(), cv.home(), d.Items, now)}, workShort(d.Items, now)...)
	}
	whole := func() string { return forms(c.Now())[0] }
	retrying := func() bool { return retryText(cv.d().Items, c.Now()) != "" }
	// The line takes only the room the pills leave. A narrow row (a column
	// of three) cuts it to a shorter form that fits whole, "52 s" at the
	// least, never to "Work…": the line is the one place that says the agent
	// works (SPEC §4).
	// The pills fold for the clock, but not beside a draft's Stop and Queue.
	least := func() float32 {
		if cp.empty() {
			return 38
		}
		return 6
	}
	box := ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Justify(s.End), s.Width(0), s.MinWidth(least), s.Grow(1), s.Overflow(s.Clip)).Label(whole).Tooltip(whole).OnClick(func() {
		if bgRuns(cv.d()) {
			cv.bgOpen.Set(true)
		}
	})
	size := box.Size()
	wide := func(text string) float32 { return c.ShapeText(text, s.FontSize(nui.FSXs), 0).Width }
	fit := func(now time.Time) string {
		w := size.Peek().Width
		fs := ui.Untrack(func() []string { return forms(now) })
		if w == 0 {
			return fs[0]
		}
		return workFit(fs, w-12, wide)
	}
	box.Children(func() {
		// Room for the clock alone: the dot gives its place up, the time is
		// the one thing the line must say.
		ui.Show(func() bool { fs, w := forms(c.Now()), size.Get().Width; return w == 0 || wide(fs[len(fs)-1]) <= w-12 }, func() { workDot(6, retrying) })
		ui.DynamicOn(retrying, func(late bool) {
			col := k.Text3
			if late {
				col = k.OrangeFG
			}
			line := nui.TickText(nui.FSXs, col, "", func(now time.Time) (string, time.Duration) {
				return fit(now), ui.Untrack(func() time.Duration { return workTick(cv.d(), now) })
			})
			// Its words changed, or its room.
			ui.WatchFunc(func() string { size.Get(); return whole() }, func(_, _ string) { line.Relayout(); line.Repaint() }, nil)
		})
	})
	// Beside the line, not in it: the line shrinks to nothing, Stop keeps its
	// width (in the line it lay over Queue).
	ui.Show(func() bool { return !cp.empty() }, cv.smallStop)
}

// workDot is the pulsing dot of an agent at work, orange while it waits to
// ask again.
func workDot(size float32, late func() bool) {
	k := nui.Tok()
	ui.DynamicOn(late, func(late bool) {
		col := k.Accent
		if late {
			col = k.Orange
		}
		nui.PulseDot(size, col, 0.35, 1400*time.Millisecond)
	})
}

// smallStop is Stop while a draft waits: the round button is Send (Queue)
// then, and Stop a small one before it.
func (cv *convo) smallStop() {
	nui.IconBtn("stop", nui.T("Stop"), 13).Disabled(cv.st.stopping).Style(s.NoShrink(true)).Tooltip(nui.T("Stop") + " (Esc)").OnClick(func() { cv.stopTurn() })
}

// workFallback is the working line where there is no composer to hold it: a
// strip of its own, with no Stop (sending and stopping need full
// permission).
func (cv *convo) workFallback() {
	k, c := nui.Tok(), ui.Current()
	at := func(now time.Time) string {
		d := cv.d()
		if !turnRuns(d) {
			return bgText(d)
		}
		return workText(cv.dir(), cv.home(), d.Items, now)
	}
	whole := func() string { return at(c.Now()) }
	stripBox().Label(nui.T("Work")).Children(func() {
		stripRow().Children(func() {
			nui.PulseDot(7, k.Accent, 0.35, 1400*time.Millisecond)
			line := nui.TickText(nui.FSSm, k.Text2, "", func(now time.Time) (string, time.Duration) {
				return ui.Untrack(func() string { return at(now) }), ui.Untrack(func() time.Duration { return workTick(cv.d(), now) })
			}).Tooltip(whole)
			ui.Watch(whole, func(_, _ string) { line.Relayout(); line.Repaint() })
		})
	})
}
