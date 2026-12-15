package agentcfg

import (
	"errors"
	"strings"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
		ok   bool
	}{
		{"2.1.340", "2.1.340", 0, true},
		{"2.1.339", "2.1.340", -1, true},
		{"2.1.340", "2.1.339", 1, true},
		{"2.10.0", "2.9.9", 1, true},
		{"v2.1.340", "2.1.340", 0, true},
		{"2.1.340 (Claude Code)", "2.1.340", 0, true},
		{"codex-cli 0.172.0", "0.171.9", 1, true},
		{"2.1", "2.1.0", 0, true},
		{"3", "2.9.9", 1, true},
		{"1.0.0-beta.2", "1.0.0", -1, true},
		{"1.0.1-beta", "1.0.0", 1, true},
		{"1.0.0+build5", "1.0.0", 0, true},
		{"", "1.0.0", 0, false},
		{"unknown", "1.0.0", 0, false},
		{"1.0.0", "", 0, false},
	} {
		got, ok := CompareVersions(c.a, c.b)
		if got != c.want || ok != c.ok {
			t.Errorf("CompareVersions(%q, %q) = %d, %v; want %d, %v", c.a, c.b, got, ok, c.want, c.ok)
		}
	}
}

func TestTooOld(t *testing.T) {
	a := &Agent{Name: "Fake", Min: "2.1.0"}
	for v, want := range map[string]bool{"2.0.9": true, "2.1.0": false, "2.1.1": false, "": false, "garbage": false, "v2.0.0-beta": true} {
		if a.TooOld(v) != want {
			t.Errorf("TooOld(%q) = %v, want %v", v, !want, want)
		}
	}
	if (&Agent{}).TooOld("0.0.1") {
		t.Error("no minimum is never too old")
	}
}

func TestCheckVersion(t *testing.T) {
	runs := 0
	version := "1.2.0 (Fake)"
	e := Env{
		LookPath: func(b string) (string, error) {
			if b == "missing" {
				return "", errors.New("not found")
			}
			return "/fake/check/" + b, nil
		},
		Output: func(path string, args ...string) ([]byte, error) {
			runs++
			if version == "" {
				return nil, errors.New("boom")
			}
			return []byte(version + "\n"), nil
		},
	}
	old := &Agent{Name: "Fake", Bin: "fakebin", Min: "1.3.0"}
	err := CheckVersion(e, old)
	if err == nil || err.Error() != "Please update Fake to 1.3.0 or later (installed: 1.2.0)." {
		t.Fatalf("err = %v", err)
	}
	// the version is asked once
	_ = CheckVersion(e, old)
	if runs != 1 {
		t.Errorf("--version ran %d times, want 1", runs)
	}
	// new enough
	if err := CheckVersion(e, &Agent{Name: "Fake", Bin: "fakebin", Min: "1.2.0"}); err != nil {
		t.Errorf("new enough: %v", err)
	}
	// no minimum: nothing is run
	runs = 0
	if err := CheckVersion(e, &Agent{Name: "Fake", Bin: "other"}); err != nil || runs != 0 {
		t.Errorf("no minimum: %v, runs %d", err, runs)
	}
	// not installed: not this check's to say
	if err := CheckVersion(e, &Agent{Name: "Fake", Bin: "missing", Min: "9"}); err != nil {
		t.Errorf("missing: %v", err)
	}
	// unreadable version does not block, and is asked again next time
	version = ""
	u := &Agent{Name: "Fake", Bin: "unreadable", Min: "9.0.0"}
	runs = 0
	for range 2 {
		if err := CheckVersion(e, u); err != nil {
			t.Errorf("unknown version blocked: %v", err)
		}
	}
	if runs != 2 {
		t.Errorf("failed asks should be retried, ran %d", runs)
	}
	version = "no numbers here"
	if err := CheckVersion(e, &Agent{Name: "Fake", Bin: "unparsed", Min: "9.0.0"}); err != nil || !strings.Contains(version, "no") {
		t.Errorf("unparseable version blocked: %v", err)
	}
}

// The gate takes MinVersion where Min is unset, by release line.
func TestMinVersionGates(t *testing.T) {
	a := &Agent{Name: "Cursor", MinVersion: "2.0.13,2026.10.21"}
	for v, old := range map[string]bool{"2.0.12": true, "2.1.0": false, "2026.10.1": true, "2026.11.2": false, "3.0.0": false} {
		if a.TooOld(v) != old {
			t.Errorf("%s: too old = %v", v, !old)
		}
	}
	if b := (&Agent{MinVersion: "1.0.88", Min: "1.0.90"}); !b.TooOld("1.0.89") {
		t.Error("Min goes first")
	}
}
