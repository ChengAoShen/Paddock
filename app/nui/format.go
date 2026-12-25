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

// Ago is Ago for a page: followed, it moves on with every read of the
// workspace.
func (p *Page) Ago(t time.Time) func() string {
	return func() string { p.Workspace(); return Ago(t) }
}

// AgoText is AgoText for a page, as Ago.
func (p *Page) AgoText(t time.Time) func() string {
	return func() string { p.Workspace(); return AgoText(t) }
}

// FirstLine is the first line of text with something in it.
func FirstLine(text string) string {
	for l := range strings.Lines(text) {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return ""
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

// ResetText says when a quota window resets, by the local day it falls
// on: "resets 15:50" today, "resets Sat 03:00" on a later day within a
// week (a reset past midnight is not today's), "resets Dec 20" after
// that; "15:50 重置", "周六 03:00 重置", "12 月 20 日重置" in Chinese.
func ResetText(at time.Time) string { return ResetWhen(at, time.Now(), false) }

// RecoverText is ResetText for an account that rests until at: "back
// Sat 03:00", "周六 03:00 恢复".
func RecoverText(at time.Time) string { return ResetWhen(at, time.Now(), true) }

// ResetWhen is ResetText (RecoverText with recover) as read at now, in
// now's time zone.
func ResetWhen(at, now time.Time, recover bool) string {
	if at.IsZero() {
		return ""
	}
	l := at.In(now.Location())
	days := localDays(now, l)
	clock := l.Format("15:04")
	zh := Lang() == "zh"
	var when string
	switch {
	case days == 0:
		when = clock
	case days > 0 && days < 7:
		if zh {
			when = weekdaysZh[l.Weekday()] + " " + clock
		} else {
			when = l.Format("Mon") + " " + clock
		}
	case zh:
		when = fmt.Sprintf("%d 月 %d 日", int(l.Month()), l.Day())
	default:
		when = l.Format("Jan 2")
	}
	return resetPhrase(when, days == 0 || days > 0 && days < 7, recover)
}

// ResetTip is the whole of a reset time, for a tooltip: "resets Sat,
// Dec 12, 2026 03:00", "2026 年 12 月 12 日 周六 03:00 重置".
func ResetTip(at time.Time) string { return ResetTipWhen(at, time.Now(), false) }

// RecoverTip is ResetTip for an account that rests until at.
func RecoverTip(at time.Time) string { return ResetTipWhen(at, time.Now(), true) }

// ResetTipWhen is ResetTip (RecoverTip with recover) in now's time zone.
func ResetTipWhen(at, now time.Time, recover bool) string {
	if at.IsZero() {
		return ""
	}
	l := at.In(now.Location())
	if Lang() == "zh" {
		return resetPhrase(fmt.Sprintf("%d 年 %d 月 %d 日 %s %s", l.Year(), int(l.Month()), l.Day(), weekdaysZh[l.Weekday()], l.Format("15:04")), true, recover)
	}
	return resetPhrase(l.Format("Mon, Jan 2, 2006 15:04"), true, recover)
}

// resetPhrase puts the verb to a time: after a clock time with a space
// in Chinese, straight after a date ("12 月 20 日重置").
func resetPhrase(when string, clock, recover bool) string {
	if Lang() == "zh" {
		verb := "重置"
		if recover {
			verb = "恢复"
		}
		if clock {
			return when + " " + verb
		}
		return when + verb
	}
	if recover {
		return "back " + when
	}
	return "resets " + when
}

// localDays is how many calendar days b's date is after a's, both read
// in their own zone's calendar (a day with a clock change is one day).
func localDays(a, b time.Time) int {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return int(time.Date(by, bm, bd, 0, 0, 0, 0, time.UTC).Sub(time.Date(ay, am, ad, 0, 0, 0, 0, time.UTC)).Hours() / 24)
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
// "3m 5s", "1h 12m" ("42 秒", "3 分 5 秒", "1 小时 12 分" in Chinese).
func DurationText(sec float64) string {
	zh := Lang() == "zh"
	// Rounded once, so 59.6s is "1m 0s", not "0m 60s".
	n := int(math.Round(max(0, sec)))
	switch {
	case n < 60:
		if zh {
			return fmt.Sprintf("%d 秒", n)
		}
		return fmt.Sprintf("%ds", n)
	case n < 3600:
		if zh {
			return fmt.Sprintf("%d 分 %d 秒", n/60, n%60)
		}
		return fmt.Sprintf("%dm %ds", n/60, n%60)
	}
	h, m := n/3600, int(math.Round(float64(n%3600)/60))
	if m == 60 {
		h, m = h+1, 0
	}
	if zh {
		return fmt.Sprintf("%d 小时 %d 分", h, m)
	}
	return fmt.Sprintf("%dh %dm", h, m)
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

// CacheText is how the prompt cache split some input, the same words on
// every page: "92% from cache · 40k written", "命中 92% · 写入 40k".
func CacheText(s client.TokenSplit) string {
	out := T("{0}% from cache", fmt.Sprintf("%.0f", s.Hit))
	if s.Write > 0 {
		out += " · " + T("{0} written", TokensText(s.Write))
	}
	return out
}

// TokensTip is input and output in full, split as CacheText splits it:
// for a tooltip ("Input 1.2M: 1.1M from cache (92%), 40k written, 60k
// fresh · Output 12k").
func TokensTip(s client.TokenSplit) string {
	return T("Input {0}: {1} from cache ({2}%), {3} written to cache, {4} fresh · Output {5}",
		TokensText(s.In), TokensText(s.Read), fmt.Sprintf("%.0f", s.Hit), TokensText(s.Write), TokensText(s.Fresh), TokensText(s.Out))
}
