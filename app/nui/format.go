package nui

import (
	"fmt"
	"math"
	"time"
)

// Formatting helpers of lib.ts, in the views' language.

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
