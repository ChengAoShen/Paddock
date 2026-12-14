package client

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"
)

// 我的时区: the person's one time zone, kept on the Hub (GET/PUT
// /v1/settings/timezone). New rules on every device and the Secretary's
// proposals default to it; each rule keeps its own zone after (changing
// 我的时区 moves none). The first device the Hub hears from sets it from
// its own zone (DeviceZone).

// DeviceZone is this device's time zone by IANA name. It is never "": TZ,
// the /etc/localtime link (macOS, Linux), time.Local's name (a phone:
// the toolkit sets time.Local to the phone's zone; Windows: windowsZone),
// a fixed Etc/GMT±N from the offset, else UTC.
func DeviceZone() string {
	if tz := os.Getenv("TZ"); tz != "" && !strings.HasPrefix(tz, ":") && validZone(tz) {
		return tz
	}
	if l, err := os.Readlink("/etc/localtime"); err == nil {
		if i := strings.Index(l, "zoneinfo/"); i >= 0 && validZone(l[i+len("zoneinfo/"):]) {
			return l[i+len("zoneinfo/"):]
		}
	}
	if n := time.Local.String(); n != "" && n != "Local" && n != "UTC" && validZone(n) {
		return n
	}
	if n := windowsZone(); n != "" {
		return n
	}
	return offsetZone(time.Now())
}

func validZone(n string) bool {
	if n == "" || n == "Local" {
		return false
	}
	_, err := time.LoadLocation(n)
	return err == nil
}

// offsetZone is a fixed zone with t's offset: Etc/GMT-8 is UTC+8 (the
// IANA names' sign is reversed); UTC when it is whole hours off.
func offsetZone(t time.Time) string {
	_, off := t.Zone()
	if off == 0 || off%3600 != 0 {
		return "UTC"
	}
	h := off / 3600
	n := fmt.Sprintf("Etc/GMT%+d", -h)
	if validZone(n) {
		return n
	}
	return "UTC"
}

// ZoneOr is tz when it is a zone, else 我的时区 in w, else this device's.
func ZoneOr(w *Workspace, tz string) string {
	if validZone(tz) {
		return tz
	}
	if w != nil && validZone(w.MyZone) {
		return w.MyZone
	}
	return DeviceZone()
}

// timezoneWire is GET/PUT /v1/settings/timezone's body.
type timezoneWire struct {
	TZ      string `json:"tz"`
	IfUnset bool   `json:"if_unset,omitempty"`
}

func (l *Live) SetTimeZone(ctx context.Context, tz string) (string, error) {
	var out timezoneWire
	if err := l.agentd.jsonReq(ctx, "PUT", "/v1/settings/timezone", timezoneWire{TZ: tz}, &out); err != nil {
		return "", err
	}
	l.wake()
	return out.TZ, nil
}

// myZone reads 我的时区, setting it from this device's zone when the Hub
// has none yet (the first device wins; a Hub without the setting: "").
func (l *Live) myZone(ctx context.Context) string {
	var out timezoneWire
	if err := l.agentd.jsonReq(ctx, "GET", "/v1/settings/timezone", nil, &out); err != nil {
		return ""
	}
	if out.TZ != "" {
		return out.TZ
	}
	if err := l.agentd.jsonReq(ctx, "PUT", "/v1/settings/timezone", timezoneWire{TZ: DeviceZone(), IfUnset: true}, &out); err != nil {
		return ""
	}
	return out.TZ
}

func (m *Mock) SetTimeZone(ctx context.Context, tz string) (string, error) {
	if !validZone(tz) {
		return "", fmt.Errorf("unknown time zone %q", tz)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.st.zone = tz
	m.notify(Change{Kind: "workspace"})
	return tz, nil
}

// mockZone is the mock Hub's 我的时区, set from the first device's zone.
func (m *Mock) mockZone() string {
	if m.st.zone == "" {
		m.st.zone = DeviceZone()
	}
	return m.st.zone
}

// zoneLabels are the zones' names in a sentence (上海时间); others by
// their city.
var zoneLabels = map[string][2]string{
	"Asia/Shanghai":       {"上海时间", "Shanghai time"},
	"Asia/Hong_Kong":      {"香港时间", "Hong Kong time"},
	"Asia/Taipei":         {"台北时间", "Taipei time"},
	"Asia/Tokyo":          {"东京时间", "Tokyo time"},
	"Asia/Singapore":      {"新加坡时间", "Singapore time"},
	"Europe/London":       {"伦敦时间", "London time"},
	"Europe/Berlin":       {"柏林时间", "Berlin time"},
	"Europe/Paris":        {"巴黎时间", "Paris time"},
	"America/New_York":    {"纽约时间", "New York time"},
	"America/Chicago":     {"芝加哥时间", "Chicago time"},
	"America/Los_Angeles": {"洛杉矶时间", "Los Angeles time"},
	"UTC":                 {"UTC", "UTC"},
}

// ZoneLabel is a zone's name in a sentence: 上海时间 / Shanghai time,
// else its city (America/Denver → Denver).
func ZoneLabel(tz string, zh bool) string {
	if l, ok := zoneLabels[tz]; ok {
		if zh {
			return l[0]
		}
		return l[1]
	}
	city := tz
	if i := strings.LastIndex(tz, "/"); i >= 0 {
		city = tz[i+1:]
	}
	city = strings.ReplaceAll(city, "_", " ")
	if zh {
		return city + " 时间"
	}
	return city + " time"
}

// SameZone says whether two zones keep the same time at t.
func SameZone(a, b string, t time.Time) bool {
	if a == b {
		return true
	}
	la, ea := time.LoadLocation(a)
	lb, eb := time.LoadLocation(b)
	if ea != nil || eb != nil {
		return false
	}
	_, oa := t.In(la).Zone()
	_, ob := t.In(lb).Zone()
	return oa == ob
}
