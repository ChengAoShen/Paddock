package session

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// While the agent works the page says for how long and what it does now,
// in one line: "Working for 1 min 12 s · Running go test ./...", or, while
// the program waits to retry a request, why and in how long.

// turnStart is when the running turn began: the person's (or Paddock's)
// last message that was not read into a turn already running. Zero when
// the items do not say.
func turnStart(items []client.Item) time.Time {
	for i := len(items) - 1; i >= 0; i-- {
		if it := &items[i]; it.Kind == "user" && !it.Steered {
			return it.Time
		}
	}
	return time.Time{}
}

// spanText is a stretch of time in words: "12 s", "1 min 12 s", "4 min",
// "2 h 5 min".
func spanText(d time.Duration) string {
	s := int(d.Round(time.Second) / time.Second)
	switch {
	case s < 60:
		return nui.T("{0} s", max(0, s))
	case s < 600:
		if s%60 == 0 {
			return nui.T("{0} min", s/60)
		}
		return nui.T("{0} min {1} s", s/60, s%60)
	case s < 3600:
		return nui.T("{0} min", s/60)
	}
	return nui.T("{0} h {1} min", s/3600, s/60%60)
}

// retryText words a retry the agent waits for, when it is the last thing
// that happened: what went wrong, and in how long it tries again
// ("Rate limited · retrying in 12 s (2/10)"). "" when it is not waiting.
func retryText(items []client.Item, now time.Time) string {
	// The last retry, unless the agent did something since (a step, a
	// thought, a reply): an approval or a checkpoint after it is no sign.
	var it *client.Item
	for i := len(items) - 1; i >= 0 && it == nil; i-- {
		x := &items[i]
		switch {
		case x.Note != nil && x.Note.Kind == "notice" && x.Note.Title == "Retrying the request":
			it = x
		case x.Kind == "permission" || x.Kind == "checkpoint" || x.Kind == "notice":
		default:
			return ""
		}
	}
	if it == nil {
		return ""
	}
	why, count, left := "", "", time.Duration(-1)
	for _, part := range strings.Split(it.Note.Detail, " · ") {
		if m := attemptOf.FindStringSubmatch(part); m != nil {
			count = m[1]
			if m[2] != "" {
				count += "/" + m[2]
			}
		} else if m := inDelay.FindStringSubmatch(part); m != nil {
			if d, err := time.ParseDuration(m[1]); err == nil && !it.Time.IsZero() {
				left = d - now.Sub(it.Time)
			}
		} else if why == "" && part != "" {
			why = nui.T(part)
		}
	}
	if why == "" {
		why = nui.T("Retrying the request")
	}
	if count == "" {
		count = "1"
	}
	if left > 0 {
		return nui.T("{0} · retrying in {1} ({2})", why, spanText(left), count)
	}
	return nui.T("{0} · retrying ({1})", why, count)
}

// nowDoing is what the agent does at the moment, from the end of the
// running turn: the step that runs, or a thought; "" when none shows.
func nowDoing(dir string, items []client.Item) string {
	for i := len(items) - 1; i >= 0; i-- {
		it := &items[i]
		switch {
		case it.Kind == "user" && !it.Steered:
			return ""
		case it.Kind == "tool" && it.Tool != nil && (it.Tool.Status == "in_progress" || it.Tool.Status == "pending"):
			t := toolTitle(dir, it.Tool)
			if it.Tool.Kind == "execute" {
				return nui.T("Running {0}", strings.Trim(t, "`"))
			}
			return t
		case it.Kind == "thought" && i == len(items)-1:
			return nui.T("Thinking…")
		case it.Kind == "agent" && i == len(items)-1:
			return nui.T("Writing…")
		}
	}
	return ""
}

// workText is the working line's words.
func workText(dir string, items []client.Item, now time.Time) string {
	head := nui.T("Working…")
	if t := turnStart(items); !t.IsZero() && now.After(t) {
		head = nui.T("Working for {0}", spanText(now.Sub(t)))
	}
	if r := retryText(items, now); r != "" {
		return head + " · " + r
	}
	if s := nowDoing(dir, items); s != "" {
		return head + " · " + s
	}
	return head
}

// workLine is the working line: a pulsing dot and its words, kept up to
// date every second.
func workLine(c *ui.Context, st *state, items []client.Item) ui.Element {
	k := nui.Tok(c)
	c.After(time.Second)
	text := workText(st.dir, items, time.Now())
	col := k.Text2
	if retryText(items, time.Now()) != "" {
		col = k.OrangeFG
	}
	return ui.Row(c).Gap(8).AlignItems(ui.Center).MinWidth(0).Shrink(1).Grow(1).Children(func() {
		dot := ui.Box(c).Size(7, 7).Radius(4).Background(k.Accent).Shrink(0)
		dot.Opacity(0.35 + 0.65*dot.Loop("pulse", 1400*time.Millisecond, ui.Bounce(ui.EaseInOut)))
		ui.Text(c, text).FontSize(nui.FSSm).TextColor(col).SingleLine().Shrink(1).MinWidth(0).Tooltip(text)
	})
}
