package client

import "testing"

func TestHubAddress(t *testing.T) {
	for _, c := range []struct{ kind, base, want string }{
		{"live", "http://127.0.0.1:3536", "127.0.0.1"},
		{"hub", "http://192.168.1.20:3536", "192.168.1.20"},
		{"hub", "http://studio.tail1234.ts.net:3536", "studio.tail1234.ts.net"},
		{"hub", "http://127.0.0.1:51234", ""},
		{"hub", "http://localhost:51234", ""},
	} {
		if got := hubAddress(c.kind, c.base); got != c.want {
			t.Errorf("hubAddress(%q, %q) = %q, want %q", c.kind, c.base, got, c.want)
		}
	}
}
