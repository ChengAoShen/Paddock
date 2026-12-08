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

// DeviceOnline is whether a machine or paired device is online, the one
// answer for every list: this machine, the source being a Hub, is online
// whenever its link to the Hub is up (the requests come from it); any
// other, as the Hub says.
func DeviceOnline(w *client.Workspace, d client.Device) bool {
	if w != nil && w.Source == "hub" && IsThisDevice(w, d) {
		return w.Hub.Online && w.Hub.Link != "offline"
	}
	return d.Online
}

// PlatformName is a device's system as people say it: Mac, iPhone,
// Android, Windows, Linux; "" for none.
func PlatformName(os string) string {
	l := strings.ToLower(os)
	switch {
	case strings.HasPrefix(l, "macos"), strings.HasPrefix(l, "darwin"), strings.HasPrefix(l, "mac"):
		return "Mac"
	case strings.HasPrefix(l, "ipados"):
		return "iPad"
	case strings.HasPrefix(l, "ios"), strings.HasPrefix(l, "iphone"):
		return "iPhone"
	case strings.HasPrefix(l, "android"):
		return "Android"
	case strings.HasPrefix(l, "windows"):
		return "Windows"
	case strings.HasPrefix(l, "linux"), strings.HasPrefix(l, "ubuntu"), strings.HasPrefix(l, "debian"), strings.HasPrefix(l, "fedora"):
		return "Linux"
	}
	return os
}

// RouteName is how a device reaches the Hub, as people know it.
func RouteName(route string) string {
	switch route {
	case "lan":
		return T("local network")
	case "private", "tailscale":
		return "Tailscale"
	case "relay":
		return T("relay")
	case "local":
		return T("this machine")
	case "direct":
		return T("direct")
	}
	return route
}

// DeviceLine is a device's quiet second line, three facts at most: its
// system, online and how, or offline and when it was last seen.
func DeviceLine(w *client.Workspace, d client.Device) string {
	var parts []string
	if os := PlatformName(d.OS); os != "" {
		parts = append(parts, os)
	}
	switch {
	case d.Revoked:
		parts = append(parts, T("Revoked"))
	case DeviceOnline(w, d):
		on := T("Online")
		if d.Route != "" {
			on += " · " + RouteName(d.Route)
		}
		parts = append(parts, on)
	case !d.LastSeen.IsZero():
		parts = append(parts, T("Offline · seen {0}", AgoText(d.LastSeen)))
	default:
		parts = append(parts, T("Offline"))
	}
	return strings.Join(parts, " · ")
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
