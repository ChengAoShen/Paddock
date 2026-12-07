package nui

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

// Pieces of the start page (newtask.tsx) and the workflow widgets
// (workflows.tsx) that other pages can use too.

// Until is how long until t, short (lib.ts until): "now", "12m", "3h 5m",
// "2d" ("现在", "12 分钟", "3 小时 5 分"… in Chinese).
func Until(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	s := time.Until(t).Seconds()
	zh := Lang() == "zh"
	if s <= 0 {
		if zh {
			return "现在"
		}
		return "now"
	}
	mins := int(math.Ceil(s / 60))
	switch {
	case mins < 60:
		if zh {
			return fmt.Sprintf("%d 分钟", mins)
		}
		return fmt.Sprintf("%dm", mins)
	case s < 86400:
		h, m := mins/60, mins%60
		switch {
		case zh && m > 0:
			return fmt.Sprintf("%d 小时 %d 分", h, m)
		case zh:
			return fmt.Sprintf("%d 小时", h)
		case m > 0:
			return fmt.Sprintf("%dh %dm", h, m)
		}
		return fmt.Sprintf("%dh", h)
	}
	if zh {
		return fmt.Sprintf("%d 天", int(math.Round(s/86400)))
	}
	return fmt.Sprintf("%dd", int(math.Round(s/86400)))
}

// FullTime is a moment with its date, for tooltips (toLocaleString):
// "Dec 7, 2026, 03:00 PM", "2026/12/7 15:00" in Chinese.
func FullTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	if Lang() == "zh" {
		return t.Local().Format("2006/1/2 15:04")
	}
	return t.Local().Format("Jan 2, 2006, 03:04 PM")
}

var weekdaysZh = [7]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}

// RunTime is a run's time, short (newtask.tsx when): "Mon 03:00", with
// the date "Mon 12/8 03:00"; "周一 03:00" in Chinese.
func RunTime(t time.Time, date bool) string {
	t = t.Local()
	wd := t.Format("Mon")
	if Lang() == "zh" {
		wd = weekdaysZh[t.Weekday()]
	}
	if date {
		return fmt.Sprintf("%s %d/%d %s", wd, int(t.Month()), t.Day(), t.Format("15:04"))
	}
	return wd + " " + t.Format("15:04")
}

// StepLabel is a numbered step's title (.label.nt-step): the number in
// an accent disc, then the label.
func StepLabel(c *ui.Context, n int, label string) ui.Element {
	k := Tok(c)
	return ui.Row(c).Gap(7).Children(func() {
		ui.Box(c).Size(17, 17).Radius(8.5).Background(k.AccentSoft).Center().Shrink(0).Children(func() {
			ui.Text(c, fmt.Sprint(n)).FontSize(FS2xs).FontWeight(600).TextColor(k.AccentInk)
		})
		SectLabel(c, label)
	})
}

// FieldRow is a label beside its control (.nt-field): the label in a
// column 88 wide, the control after it.
func FieldRow(c *ui.Context, label string, control func()) ui.Element {
	return ui.Row(c).Gap(10).MinHeight(30).Children(func() {
		SectLabel(c, label).Width(88).Shrink(0)
		ui.Row(c).Grow(1).MinWidth(0).Gap(8).Wrap().Children(control)
	})
}

// Well is a sunken box (.well, .nt-mini-box): the well's color, rounded.
func Well(c *ui.Context) ui.Element {
	return ui.Column(c).Background(Tok(c).Well).Radius(RTile)
}
