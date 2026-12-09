package session

import (
	"strings"
	"testing"
	"time"

	"paddock/app/client"
)

// The allowance line says when it is back, in the reader's clock.
func TestAllowanceNote(t *testing.T) {
	at := time.Now().Add(2 * time.Hour)
	n := &client.Note{Kind: "allowance", Title: client.AllowanceWaiting, Detail: at.Format(time.RFC3339)}
	if s := noteText(n); !strings.HasPrefix(s, "Out of allowance, back at ") || !strings.HasSuffix(s, at.Local().Format("15:04")) {
		t.Fatalf("waiting: %q", s)
	}
	n.Title = client.AllowanceResumed
	if s := noteText(n); s != "Allowance is back; continuing" {
		t.Fatalf("resumed: %q", s)
	}
}
