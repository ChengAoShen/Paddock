package nui

import (
	"fmt"
	"math"
)

// Pieces the session page made that other pages can use too: lib.ts's
// formatting helpers (duration, tokens, file sizes).
// (ShortPaths, Clock, Can and StatePill are in widgets_board.go.)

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
