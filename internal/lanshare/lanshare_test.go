package lanshare

import (
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paddock/internal/pairing"
)

func TestSwitchKeepsOtherSettings(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, SettingsFile)
	if err := os.WriteFile(path, []byte(`{"relay":"off","listen":":4537"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if Load(home).On {
		t.Fatal("on by default")
	}
	if err := SetOn(home, true); err != nil || !Load(home).On {
		t.Fatalf("on: %v", err)
	}
	if err := SetOn(home, false); err != nil || Load(home).On {
		t.Fatalf("off: %v", err)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), `"relay": "off"`) || !strings.Contains(string(b), `":4537"`) {
		t.Fatalf("other settings lost: %s", b)
	}
	if a := (Settings{}).ListenAddr("127.0.0.1:5095"); a != ":5099" {
		t.Fatalf("listen %s", a)
	}
	if a := (Settings{}).ListenAddr("127.0.0.1:3535"); a != ":3539" {
		t.Fatalf("listen %s", a)
	}
}

func TestPolicyModelRequestsOnly(t *testing.T) {
	for _, c := range []struct {
		perm         pairing.Perm
		method, path string
		ok           bool
	}{
		{pairing.PermPool, "POST", "/v1/messages", true},
		{pairing.PermPool, "POST", "/v1/responses", true},
		{pairing.PermPool, "POST", "/v1/chat/completions", true},
		{pairing.PermPool, "GET", "/v1/models", true},
		{pairing.PermPool, "GET", "/paddock/status", false},
		{pairing.PermPool, "PUT", "/paddock/settings", false},
		{pairing.PermPool, "GET", "/v1/messages", false},
		{pairing.PermPool, "POST", "/s/x/v1/messages", false},
		{pairing.PermFull, "POST", "/v1/messages", false},
	} {
		r := httptest.NewRequest(c.method, c.path, nil)
		if got := PoolPolicy(c.perm, r); got != c.ok {
			t.Errorf("%s %s %s: %v", c.perm, c.method, c.path, got)
		}
	}
	// the pool permission includes nothing, and nothing includes it
	for _, p := range []pairing.Perm{pairing.PermView, pairing.PermApprove, pairing.PermFull} {
		if pairing.PermPool.Allows(p) || p.Allows(pairing.PermPool) {
			t.Errorf("pool and %s overlap", p)
		}
	}
}

func TestStoreLimitsAndDays(t *testing.T) {
	home := t.TempDir()
	s := OpenStore(home)
	now := time.Date(2026, 12, 9, 23, 0, 0, 0, time.Local)
	s.now = func() time.Time { return now }
	if err := s.SetLimits("d1", Limits{RequestsDay: 2, TokensDay: 100}); err != nil {
		t.Fatal(err)
	}
	if s.Admit("d1") != nil || s.Admit("d1") != nil {
		t.Fatal("within the limit, refused")
	}
	var le *LimitError
	if err := s.Admit("d1"); !errors.As(err, &le) || le.What != "requests" || le.Until.Day() != 10 {
		t.Fatalf("third request: %v", err)
	}
	// the next day it may again; tokens count too
	now = now.Add(2 * time.Hour)
	if err := s.Admit("d1"); err != nil {
		t.Fatal(err)
	}
	s.Used("d1", 80, 30)
	if err := s.Admit("d1"); !errors.As(err, &le) || le.What != "tokens" {
		t.Fatalf("over tokens: %v", err)
	}
	u := s.Get("d1")
	if u.Today.Requests != 1 || u.Today.Tokens() != 110 || u.Total.Requests != 3 {
		t.Fatalf("use %+v", u)
	}
	// kept across a restart once flushed; written at most once a minute
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	again := OpenStore(home)
	again.now = s.now
	if got := again.Get("d1"); got.Total.Requests != 3 || got.Limits.RequestsDay != 2 {
		t.Fatalf("after a restart %+v", got)
	}
}

// A borrower's use is written at most once a minute however many
// requests it sends: the disk stays quiet.
func TestStoreQuietDisk(t *testing.T) {
	home := t.TempDir()
	s := OpenStore(home)
	now := time.Now()
	s.now = func() time.Time { return now }
	path := filepath.Join(home, StoreFile)
	_ = s.Admit("d1") // the first change is written
	fi1, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100; i++ {
		now = now.Add(100 * time.Millisecond)
		_ = s.Admit("d1")
		s.Used("d1", 10, 10)
	}
	fi2, _ := os.Stat(path)
	if !fi2.ModTime().Equal(fi1.ModTime()) {
		t.Fatal("written again within the minute")
	}
	now = now.Add(time.Minute)
	_ = s.Admit("d1")
	if fi3, _ := os.Stat(path); fi3.ModTime().Equal(fi1.ModTime()) && fi3.Size() == fi1.Size() {
		t.Fatal("not written after a minute")
	}
}

func TestSourceID(t *testing.T) {
	a, b := Source{HubID: "hub-a"}, Source{HubID: "hub-b"}
	if a.ID() == b.ID() || !strings.HasPrefix(a.ID(), "lan-") || len(a.ID()) != 10 || a.ID() != (Source{HubID: "hub-a"}).ID() {
		t.Fatalf("ids %s %s", a.ID(), b.ID())
	}
}
