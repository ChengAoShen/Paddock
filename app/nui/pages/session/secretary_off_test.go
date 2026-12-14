package session

import (
	"testing"

	"paddock/app/client"
)

// /session/secretary with the Bot off is the empty state, not an error.
func TestSecretaryOff(t *testing.T) {
	off := &client.Workspace{Secretary: &client.Secretary{}}
	on := &client.Workspace{Secretary: &client.Secretary{SecretarySettings: client.SecretarySettings{Enabled: true}}}
	cases := []struct {
		w    *client.Workspace
		id   string
		want bool
	}{
		{off, "secretary", true},
		{off, "a-lead", false},
		{on, "secretary", false},
		{nil, "secretary", false},
		{&client.Workspace{}, "secretary", false},
	}
	for _, c := range cases {
		if got := secretaryOff(c.w, c.id); got != c.want {
			t.Errorf("secretaryOff(%v, %q) = %v, want %v", c.w != nil, c.id, got, c.want)
		}
	}
}
