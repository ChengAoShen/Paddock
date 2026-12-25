package nui

import (
	"testing"

	"paddock/app/client"
)

// The filters of the board and the conversations offer the same: each
// program once, by name; the machines agents run on, not the phones or
// apps paired with the Hub.
func TestFilterOptions(t *testing.T) {
	w := &client.Workspace{
		Agents:  []client.Agent{{Program: "codex", ProgramName: "Codex"}, {Program: "claude", ProgramName: "Claude Code", Device: "build"}, {Program: "codex", ProgramName: "Codex"}},
		Devices: []client.Device{{Name: "build", Kind: "ssh"}, {Name: "arm", Kind: "ssh"}, {Name: "iPhone", Kind: "phone"}, {Name: "laptop", Kind: "desktop"}}}
	w.Hub.Name = "studio"
	values := func(opts []Option) (out string) {
		for _, o := range opts {
			out += o.Value + " "
		}
		return out
	}
	if got := values(ProgramOptions(w)); got != "claude codex " {
		t.Errorf("programs %s", got)
	}
	if got := values(DeviceOptions(w)); got != "arm build studio " {
		t.Errorf("machines %s", got)
	}
}
