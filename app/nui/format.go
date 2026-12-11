package nui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"paddock/app/client"
)

// The words the pages show for times, durations, sizes, counts and
// money (lib.ts), in the views' language. Text only: nothing here builds
// an element. One place for each format, so that two pages never say the
// same moment in two ways.

// Ago is how long ago t was, short: "now", "5m", "3h", "2d" ("刚刚",
// "5 分钟"… in Chinese).
func Ago(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	s := math.Max(0, time.Since(t).Seconds())
	zh := Lang() == "zh"
	unit := func(n float64, en, cn string) string {
		if zh {
			return fmt.Sprintf("%d %s", int(math.Round(n)), cn)
		}
		return fmt.Sprintf("%d%s", int(math.Round(n)), en)
	}
	switch {
	case s < 45:
		if zh {
			return "刚刚"
		}
		return "now"
	case s < 3600:
		return unit(s/60, "m", "分钟")
	case s < 86400:
		return unit(s/3600, "h", "小时")
	}
	return unit(s/86400, "d", "天")
}

// AgoText is Ago as a phrase: "5m ago", or "now" when just now.
func AgoText(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	if time.Since(t) < 45*time.Second {
		return Ago(t)
	}
	return T("{0} ago", Ago(t))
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

// Clock is a time of day as the pages write it (lib.ts clock): "02:30 PM",
// "14:30" in Chinese.
func Clock(t time.Time) string {
	if Lang() == "zh" {
		return t.Local().Format("15:04")
	}
	return t.Local().Format("03:04 PM")
}

// ResetText says when a quota window resets (lib.ts resetText): the time
// of day within a day, else the date.
func ResetText(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	l := at.Local()
	soon := time.Until(at) < 24*time.Hour
	if Lang() == "zh" {
		if soon {
			return l.Format("15:04") + " 重置"
		}
		return fmt.Sprintf("%d 月 %d 日重置", int(l.Month()), l.Day())
	}
	if soon {
		return "resets " + l.Format("15:04")
	}
	return "resets " + l.Format("Jan 2")
}

// CreditsText is what an account holds besides its windows (a ChatGPT
// account's credits), for its card and Routing: "Credits · 350 left",
// "Credits · unlimited", "Credits · none left"; "" when nothing is told.
func CreditsText(cr *client.Credits) string {
	switch {
	case cr == nil:
		return ""
	case cr.Unlimited:
		return T("Credits · unlimited")
	case cr.Told && cr.Balance > 0:
		return T("Credits · {0} left", strconv.FormatFloat(math.Round(cr.Balance*100)/100, 'f', -1, 64))
	case cr.On:
		return T("Credits · some left")
	}
	return T("Credits · none left")
}

// Money is a cost (lib.ts money): "$5.21", "$120".
func Money(usd float64) string {
	if usd >= 100 {
		return fmt.Sprintf("$%.0f", usd)
	}
	return fmt.Sprintf("$%.2f", usd)
}

// ClipName shortens a name to about twelve Latin letters or as many
// CJK characters as fit (canvas_nodes.tsx clipName).
func ClipName(s string) string {
	w := 0.0
	rs := []rune(s)
	for i, r := range rs {
		if r >= 0x2e80 && r <= 0x9fff || r >= 0xac00 && r <= 0xd7af || r >= 0xf900 && r <= 0xfaff || r >= 0xff00 && r <= 0xffef {
			w++
		} else {
			w += .6
		}
		if w > 12.01 {
			return strings.TrimRight(string(rs[:i]), " ") + "…"
		}
	}
	return s
}

// AgentsText counts agents: "1 agent", "3 agents".
func AgentsText(n int) string {
	if n == 1 {
		return T("{0} agent", n)
	}
	return T("{0} agents", n)
}

// DurationText is a duration in seconds, short (lib.ts duration): "42s",
// "3m 5s", "1h 12m".
func DurationText(sec float64) string {
	switch {
	case sec < 60:
		return fmt.Sprintf("%ds", int(math.Round(sec)))
	case sec < 3600:
		return fmt.Sprintf("%dm %ds", int(sec/60), int(math.Round(math.Mod(sec, 60))))
	}
	return fmt.Sprintf("%dh %dm", int(sec/3600), int(math.Round(math.Mod(sec, 3600)/60)))
}

// TokensText is a token count, short (lib.ts tokens): "812", "4.2k", "452k", "1.3M".
func TokensText(n int64) string {
	f := float64(n)
	switch {
	case f >= 1e7:
		return fmt.Sprintf("%.0fM", f/1e6)
	case f >= 1e6:
		return fmt.Sprintf("%.1fM", f/1e6)
	case f >= 1e4:
		return fmt.Sprintf("%.0fk", f/1e3)
	case f >= 1e3:
		return fmt.Sprintf("%.1fk", f/1e3)
	}
	return fmt.Sprint(n)
}

// SizeText is a file's size (session.tsx fileSize): "820 B", "14 KB", "2.4 MB".
func SizeText(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%d KB", int(math.Round(float64(n)/1024)))
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
}

// Bytes is a size for people (lib.ts bytes).
func Bytes(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	case n < 1024*1024*1024:
		return fmt.Sprintf("%.1f MB", float64(n)/1024/1024)
	}
	return fmt.Sprintf("%.1f GB", float64(n)/1024/1024/1024)
}
