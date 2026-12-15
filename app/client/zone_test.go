package client

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// DeviceZone is never "": with no TZ and time.Local a bare offset (a
// phone before the toolkit names it, Windows), it gives a fixed zone.
func TestDeviceZoneNeverEmpty(t *testing.T) {
	defer func(l *time.Location) { time.Local = l }(time.Local)
	t.Setenv("TZ", "")
	for _, loc := range []*time.Location{time.FixedZone("", 8*3600), time.FixedZone("", 0), time.FixedZone("", 5*3600+1800)} {
		time.Local = loc
		if z := DeviceZone(); z == "" || !ValidZone(z) {
			t.Fatalf("DeviceZone() = %q for %v", z, loc)
		}
	}
	// A phone: the toolkit makes time.Local the phone's named zone.
	tokyo, _ := time.LoadLocation("Asia/Tokyo")
	time.Local = tokyo
	if z := DeviceZone(); z == "" {
		t.Fatal("empty")
	}
	if got := offsetZone(time.Date(2026, 1, 1, 0, 0, 0, 0, time.FixedZone("", 8*3600))); got != "Etc/GMT-8" {
		t.Fatalf("offsetZone = %q", got)
	}
}

// The first device sets an unset 我的时区 and later reads only read it; a
// device the Hub refuses the setting tries once, not on every read.
func TestMyZoneSetOnceNotEveryRead(t *testing.T) {
	for _, refuse := range []bool{false, true} {
		var mu sync.Mutex
		stored, puts := "", 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/settings/timezone" {
				http.NotFound(w, r)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			if r.Method == http.MethodPut {
				puts++
				if refuse {
					http.Error(w, `{"error":"view permission"}`, http.StatusForbidden)
					return
				}
				var in timezoneWire
				json.NewDecoder(r.Body).Decode(&in)
				if stored == "" || !in.IfUnset {
					stored = in.TZ
				}
			}
			json.NewEncoder(w).Encode(timezoneWire{TZ: stored})
		}))
		l := &Live{agentd: &Agentd{Base: server.URL, HTTP: server.Client()}}
		var got string
		for range 5 {
			got = l.myZone(t.Context())
		}
		server.Close()
		switch {
		case puts != 1:
			t.Fatalf("refused %v: %d PUTs over 5 reads, want 1", refuse, puts)
		case !refuse && (got == "" || stored != got):
			t.Fatalf("the first device did not set it: read %q, stored %q", got, stored)
		case refuse && got != "":
			t.Fatalf("refused, yet read %q", got)
		}
	}
}

func TestSameZoneAcrossDST(t *testing.T) {
	// New York and Chicago differ by an hour all year.
	if SameZone("America/New_York", "America/Chicago", time.Date(2027, 3, 13, 12, 0, 0, 0, time.UTC)) {
		t.Fatal("NY = Chicago")
	}
	// Etc/GMT+5 equals New York only in winter (EST).
	if !SameZone("America/New_York", "Etc/GMT+5", time.Date(2027, 3, 13, 12, 0, 0, 0, time.UTC)) {
		t.Fatal("winter")
	}
	if SameZone("America/New_York", "Etc/GMT+5", time.Date(2027, 3, 15, 12, 0, 0, 0, time.UTC)) {
		t.Fatal("summer")
	}
}
