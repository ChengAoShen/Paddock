package nodes

import (
	"os"
	"strings"
	"testing"
)

// The app names this Hub as it shows it (its label, the computer's name):
// a session placed there runs here, where it was refused as "no node".
func TestPickTakesTheHubsOwnNames(t *testing.T) {
	h := &Hub{opts: HubOptions{Home: t.TempDir()}}
	host, _ := os.Hostname()
	for _, name := range []string{ComputerName(), host, strings.TrimSuffix(host, ".local"), strings.ToUpper(ComputerName())} {
		if name == "" {
			continue
		}
		got, err := h.Pick(name, "fake")
		if err != nil || got != "" {
			t.Errorf("Pick(%q) = %q, %v: want this machine", name, got, err)
		}
	}
	if err := h.SetLabel("local", "My Hub"); err != nil {
		t.Fatal(err)
	}
	if got, err := h.Pick("My Hub", "fake"); err != nil || got != "" {
		t.Errorf("the Hub's label: %q, %v", got, err)
	}
	if _, err := h.Pick("no-such-machine", "fake"); err == nil {
		t.Error("an unknown machine was taken")
	}
}
