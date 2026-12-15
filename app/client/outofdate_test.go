package client

import "testing"

func TestProgramOutOfDate(t *testing.T) {
	for _, c := range []struct {
		p    Program
		want bool
	}{
		{Program{Installed: true, Version: "1.0.0", MinVersion: "1.2.0"}, true},
		{Program{Installed: true, Version: "v1.2.0 (Fake)", MinVersion: "1.2.0"}, false},
		{Program{Installed: true, Version: "", MinVersion: "1.2.0"}, false},
		{Program{Installed: true, Version: "odd", MinVersion: "1.2.0"}, false},
		{Program{Installed: true, Version: "1.0.0"}, false},
		{Program{Version: "1.0.0", MinVersion: "1.2.0"}, false},
	} {
		if got := c.p.OutOfDate(); got != c.want {
			t.Errorf("%+v: OutOfDate = %v, want %v", c.p, got, c.want)
		}
	}
}
