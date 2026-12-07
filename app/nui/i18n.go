package nui

import (
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
)

// Strings are English in the code and Chinese from the tables: zh_gen.go
// (carried over from the former web pages' zh.ts, zh_pages.ts and
// agentd_zh.ts: exact strings and agentd's patterns) and zh_native*.go.
// T fills {0}, {1}… in either language:
//
//	ui.Text(c, nui.T("Settings"))
//	ui.Text(c, nui.T("{0} running", n))
//
// A new string goes into zh_native.go (or the zh_native_*.go of its
// pages); TestStringsHaveChinese finds the ones missing.

var lang atomic.Value // "zh" | "en"

func init() { lang.Store("en") }

// Lang is the views' language: "zh" or "en".
func Lang() string { return lang.Load().(string) }

// SetLang sets the views' language ("zh" or "en"). The App sets it from
// the settings; tests and tools may set it directly.
func SetLang(l string) {
	if l != "zh" {
		l = "en"
	}
	lang.Store(l)
}

// T translates an English string and fills its {0}, {1}… with args.
func T(s string, args ...any) string {
	out := s
	if Lang() == "zh" {
		if z, ok := zhStrings[s]; ok {
			out = z
		} else if z, ok := zhNative[s]; ok {
			out = z
		}
	}
	if len(args) == 0 || !strings.Contains(out, "{") {
		return out
	}
	var b strings.Builder
	for i := 0; i < len(out); i++ {
		if out[i] == '{' {
			if end := strings.IndexByte(out[i:], '}'); end > 1 {
				if n, err := strconv.Atoi(out[i+1 : i+end]); err == nil {
					if n < len(args) {
						b.WriteString(fmt.Sprint(args[n]))
					}
					i += end
					continue
				}
			}
		}
		b.WriteByte(out[i])
	}
	return b.String()
}

// HasZh tells whether the tables translate s (for tests of new strings).
func HasZh(s string) bool {
	_, ok := zhStrings[s]
	_, ok2 := zhNative[s]
	return ok || ok2
}

// AgentdText is agentd's English messages (library notes, reasons,
// errors) in the views' language: known ones in Chinese, others as they
// are (agentd_zh.ts).
func AgentdText(s string) string {
	if Lang() != "zh" || s == "" {
		return s
	}
	k := strings.TrimSpace(s)
	if z, ok := agentdExact[k]; ok {
		return z
	}
	for _, p := range agentdPatterns {
		if p.re.MatchString(k) {
			return p.re.ReplaceAllString(k, p.zh)
		}
	}
	return s
}
