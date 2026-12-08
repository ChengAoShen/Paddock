package nui

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// A machine is always shown by its name; the one the app runs on has a
// grey "This machine" tag beside it (ThisMachineTag), never in place of
// its name.

// MachineName is a machine's name as shown: without a ".local" suffix.
func MachineName(s string) string { return strings.TrimSuffix(s, ".local") }

// AgentMachine is the name of the machine an agent of the workspace runs
// on (device, "" for the Hub's own) and whether it is this machine.
func AgentMachine(w *client.Workspace, device string) (name string, here bool) {
	if w == nil {
		return MachineName(device), false
	}
	if device == "" {
		device = w.Hub.Name
	}
	return MachineName(device), IsHere(w, device)
}

// IsHere tells whether the machine the Hub calls name is the one the app
// runs on.
func IsHere(w *client.Workspace, name string) bool {
	if w == nil || name == "" {
		return false
	}
	if w.Source != "hub" && name == w.Hub.Name {
		return true // this machine is the Hub
	}
	return w.Here != "" && strings.EqualFold(MachineName(name), MachineName(w.Here))
}

// ThisMachineTag is the grey tag beside this machine's name, as the
// Hub's "Hub" tag is beside its own.
func ThisMachineTag(c *ui.Context) ui.Element { return Chip(c, "", T("This machine")) }

// IsThisDevice: d, a machine of w, is the one the app runs on (the client
// marks it; another machine's Hub is never this one).
func IsThisDevice(w *client.Workspace, d client.Device) bool {
	return d.This && (w == nil || w.Source != "hub" || d.Kind != "hub")
}

// MachineTags are the grey tags after a machine's name: "Hub" for the
// Hub, "This machine" for the one the app runs on; both for a Hub that
// is this machine.
func MachineTags(c *ui.Context, w *client.Workspace, d client.Device) {
	if d.Kind == "hub" {
		Chip(c, "", T("Hub"))
	}
	if IsThisDevice(w, d) {
		ThisMachineTag(c)
	}
}

// MachineOption is a machine as a choice of a picker: its name, with
// "This machine" beside it for this one.
func MachineOption(w *client.Workspace, name string) Option {
	o := Option{Value: name, Label: MachineName(name)}
	if IsHere(w, name) {
		o.Hint = T("This machine")
	}
	return o
}
