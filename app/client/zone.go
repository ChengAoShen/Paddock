package client

import (
	"context"
	"fmt"
	"os"
	"strconv"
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
	if tz := os.Getenv("TZ"); tz != "" && !strings.HasPrefix(tz, ":") && ValidZone(tz) {
		return tz
	}
	if l, err := os.Readlink("/etc/localtime"); err == nil {
		if i := strings.Index(l, "zoneinfo/"); i >= 0 && ValidZone(l[i+len("zoneinfo/"):]) {
			return l[i+len("zoneinfo/"):]
		}
	}
	if n := time.Local.String(); n != "" && n != "Local" && n != "UTC" && ValidZone(n) {
		return n
	}
	if n := windowsZone(); n != "" {
		return n
	}
	return offsetZone(time.Now())
}

func ValidZone(n string) bool {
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
	if ValidZone(n) {
		return n
	}
	return "UTC"
}

// ZoneOr is tz when it is a zone, else 我的时区 in w, else this device's.
func ZoneOr(w *Workspace, tz string) string {
	if ValidZone(tz) {
		return tz
	}
	if w != nil && ValidZone(w.MyZone) {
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
// has none yet (the first device wins; a Hub without the setting: ""). A
// device sets it once for each zone it is in: again only when its own
// zone changed (each try is a request, and a write that has every kept
// list read again; a Hub that refuses it, to a device with view
// permission, was asked on every read).
func (l *Live) myZone(ctx context.Context) string {
	var out timezoneWire
	if err := l.agentd.jsonReq(ctx, "GET", "/v1/settings/timezone", nil, &out); err != nil {
		return ""
	}
	if out.TZ != "" {
		return out.TZ
	}
	mine := DeviceZone()
	l.zoneMu.Lock()
	tried := l.zonePut == mine
	l.zonePut = mine
	l.zoneMu.Unlock()
	if tried {
		return ""
	}
	if err := l.agentd.jsonReq(ctx, "PUT", "/v1/settings/timezone", timezoneWire{TZ: mine, IfUnset: true}, &out); err != nil {
		return ""
	}
	return out.TZ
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

// AllZones are the zones the picker searches: the main IANA ones, one or
// more for each part of the world (Go has no list of its own).
var AllZones = []string{
	"UTC",
	"Africa/Abidjan", "Africa/Algiers", "Africa/Cairo", "Africa/Casablanca", "Africa/Johannesburg", "Africa/Lagos", "Africa/Nairobi", "Africa/Tunis",
	"America/Anchorage", "America/Argentina/Buenos_Aires", "America/Bogota", "America/Caracas", "America/Chicago", "America/Denver",
	"America/Halifax", "America/Havana", "America/Lima", "America/Los_Angeles", "America/Mexico_City", "America/New_York",
	"America/Phoenix", "America/Santiago", "America/Sao_Paulo", "America/St_Johns", "America/Toronto", "America/Vancouver",
	"Asia/Almaty", "Asia/Baghdad", "Asia/Bangkok", "Asia/Colombo", "Asia/Dhaka", "Asia/Dubai", "Asia/Ho_Chi_Minh", "Asia/Hong_Kong",
	"Asia/Istanbul", "Asia/Jakarta", "Asia/Jerusalem", "Asia/Kabul", "Asia/Karachi", "Asia/Kathmandu", "Asia/Kolkata",
	"Asia/Kuala_Lumpur", "Asia/Macau", "Asia/Manila", "Asia/Riyadh", "Asia/Seoul", "Asia/Shanghai", "Asia/Singapore", "Asia/Taipei",
	"Asia/Tashkent", "Asia/Tehran", "Asia/Tokyo", "Asia/Ulaanbaatar", "Asia/Yangon",
	"Atlantic/Azores", "Atlantic/Reykjavik",
	"Australia/Adelaide", "Australia/Brisbane", "Australia/Darwin", "Australia/Melbourne", "Australia/Perth", "Australia/Sydney",
	"Europe/Amsterdam", "Europe/Athens", "Europe/Berlin", "Europe/Brussels", "Europe/Dublin", "Europe/Helsinki", "Europe/Istanbul",
	"Europe/Kyiv", "Europe/Lisbon", "Europe/London", "Europe/Madrid", "Europe/Moscow", "Europe/Oslo", "Europe/Paris",
	"Europe/Prague", "Europe/Rome", "Europe/Stockholm", "Europe/Vienna", "Europe/Warsaw", "Europe/Zurich",
	"Pacific/Auckland", "Pacific/Fiji", "Pacific/Guam", "Pacific/Honolulu", "Pacific/Tongatapu",
}

// ZoneMatch says whether tz fits what was typed: a part of its name or
// label ("shang", "asia", "上海"), or its UTC offset now, as "+8",
// "UTC+08", "GMT-5", "+5:30" (the offset must be the same, so "+5" is
// not +5:30). An empty q fits every zone.
func ZoneMatch(q, tz string, now time.Time) bool {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return true
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return false
	}
	if want, ok := parseOffset(q); ok {
		_, off := now.In(loc).Zone()
		return off == want
	}
	q = strings.ReplaceAll(q, "_", " ")
	hay := strings.ToLower(strings.ReplaceAll(tz, "_", " ") + " " + ZoneLabel(tz, true) + " " + ZoneLabel(tz, false))
	for _, w := range strings.Fields(q) {
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return true
}

// parseOffset reads a signed UTC offset ("+8", "utc+08", "gmt-5",
// "+05:30", "+0530") in seconds. A bare "utc" or "gmt" is no offset.
func parseOffset(q string) (int, bool) {
	q = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(q, "utc"), "gmt"))
	if len(q) < 2 || (q[0] != '+' && q[0] != '-') {
		return 0, false
	}
	sign := 1
	if q[0] == '-' {
		sign = -1
	}
	h, m, hasColon := strings.Cut(q[1:], ":")
	if !hasColon && len(h) > 2 {
		if len(h) != 4 {
			return 0, false
		}
		h, m = h[:2], h[2:]
	}
	hh, err := strconv.Atoi(h)
	if err != nil || hh > 14 {
		return 0, false
	}
	mm := 0
	if m != "" {
		if mm, err = strconv.Atoi(m); err != nil || mm > 59 {
			return 0, false
		}
	}
	return sign * (hh*3600 + mm*60), true
}
