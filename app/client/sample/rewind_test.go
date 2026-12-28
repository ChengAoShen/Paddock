package sample

import (
	"testing"

	"paddock/app/client"
)

// TestMockRewindTo: rewinding to a user message drops it and what follows;
// an agent message cannot be rewound to.
func TestMockRewindTo(t *testing.T) {
	m := New(false)
	ctx := t.Context()
	d, err := m.Session(ctx, "a-lead")
	if err != nil {
		t.Fatal(err)
	}
	var user, reply string
	for _, it := range d.Items {
		if it.Kind == "user" && user == "" {
			user = it.ID
		}
		if it.Kind == "agent" && reply == "" {
			reply = it.ID
		}
	}
	if err := m.RewindTo(ctx, "a-lead", client.Item{ID: reply}); err == nil {
		t.Error("rewound to an agent message")
	}
	if err := m.RewindTo(ctx, "a-lead", client.Item{ID: user}); err != nil {
		t.Fatal(err)
	}
	d, _ = m.Session(ctx, "a-lead")
	for _, it := range d.Items {
		if it.Kind == "user" || it.Kind == "agent" {
			t.Errorf("%s %s survived the rewind", it.Kind, it.ID)
		}
	}
	if n := len(d.Items); n == 0 || d.Items[n-1].Kind != "checkpoint" {
		t.Errorf("no note after the rewind: %+v", d.Items)
	}
}
