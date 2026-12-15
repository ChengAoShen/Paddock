package team

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// 我的时区: the person's one time zone, kept on the Hub so every device
// (a Mac in Shanghai, a phone abroad) gives new rules and the
// Secretary's proposals the same zone. The first device to ask sets it
// from its own zone (if_unset); Settings changes it. Changing it never
// moves rules already saved: each keeps its own When.TZ.

const timezoneKey = "person/timezone"

// TimeZone is the person's zone ("" before any device set it).
func (h *Hub) TimeZone() string {
	v, _ := h.db.GetKV(timezoneKey)
	return v
}

// ValidZone checks an IANA zone name ("" and "Local" are not one).
func ValidZone(tz string) error {
	tz = strings.TrimSpace(tz)
	if tz == "" || tz == "Local" {
		return errors.New("give a time zone such as Asia/Shanghai")
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return fmt.Errorf("unknown time zone %q", tz)
	}
	return nil
}

// SetTimeZone sets the person's zone; ifUnset sets it only when none is
// set yet (a device's first default). It returns the zone in force.
func (h *Hub) SetTimeZone(tz string, ifUnset bool) (string, error) {
	tz = strings.TrimSpace(tz)
	if err := ValidZone(tz); err != nil {
		return h.TimeZone(), BadRequest(err)
	}
	h.tzMu.Lock()
	defer h.tzMu.Unlock()
	if cur := h.TimeZone(); ifUnset && cur != "" {
		return cur, nil
	}
	if err := h.db.PutKV(timezoneKey, tz); err != nil {
		return "", err
	}
	return tz, nil
}

// timezoneRoutes:
//
//	GET /v1/settings/timezone  {tz}
//	PUT /v1/settings/timezone  {tz, if_unset} → {tz}
func (h *Hub) timezoneRoutes(mux *http.ServeMux) {
	type body struct {
		TZ      string `json:"tz"`
		IfUnset bool   `json:"if_unset,omitempty"`
	}
	mux.HandleFunc("GET /v1/settings/timezone", func(w http.ResponseWriter, r *http.Request) {
		Reply(w, body{TZ: h.TimeZone()}, nil)
	})
	mux.HandleFunc("PUT /v1/settings/timezone", func(w http.ResponseWriter, r *http.Request) {
		var b body
		if !Decode(w, r, &b) {
			return
		}
		tz, err := h.SetTimeZone(b.TZ, b.IfUnset)
		Reply(w, body{TZ: tz}, err)
	})
}
