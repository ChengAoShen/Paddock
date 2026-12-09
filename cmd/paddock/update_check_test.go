package main

import (
	"strings"
	"testing"

	"paddock/internal/selfupdate"
)

// `paddock update --check` names a newer release even when this CLI cannot
// take it itself (its services run from another file, or it is installed
// where the user cannot write), and stops; without a newer one it says so.
func TestCheckText(t *testing.T) {
	msg, done := checkText(selfupdate.Plan{Current: "0.0.4", Latest: "0.0.5", Available: true, Manual: "Paddock's gateway runs from another file (/x): someone at this machine updates it there."}, true)
	if !done || !strings.Contains(msg, "0.0.5 is available; this is 0.0.4") || !strings.Contains(msg, "another file") {
		t.Errorf("manual: %v %q", done, msg)
	}
	if msg, done := checkText(selfupdate.Plan{Current: "dev", Manual: "This is a development build of Paddock: build it again from its source."}, true); !done || strings.Contains(msg, "available") || !strings.Contains(msg, "development build") {
		t.Errorf("dev: %v %q", done, msg)
	}
	if msg, done := checkText(selfupdate.Plan{Current: "0.0.5", Latest: "0.0.5"}, true); !done || !strings.Contains(msg, "latest") {
		t.Errorf("latest: %v %q", done, msg)
	}
	if msg, done := checkText(selfupdate.Plan{Current: "0.0.4", Latest: "0.0.5", Available: true}, true); !done || !strings.Contains(msg, "Run `paddock update`") {
		t.Errorf("check: %v %q", done, msg)
	}
	if _, done := checkText(selfupdate.Plan{Current: "0.0.4", Latest: "0.0.5", Available: true}, false); done {
		t.Error("update stopped before updating")
	}
}
