package nui

import (
	"context"
	"os"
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

// SameMachine tells whether two of the Hub's names of machines are one
// ("" is the Hub's own), whatever their ".local" or case.
func SameMachine(w *client.Workspace, a, b string) bool {
	if w != nil {
		if a == "" {
			a = w.Hub.Name
		}
		if b == "" {
			b = w.Hub.Name
		}
	}
	return strings.EqualFold(MachineName(a), MachineName(b))
}

// FilesHere tells whether the files of a machine of the Hub (device, ""
// for the Hub's own) can be opened by this app: the desktop app, running
// on that machine. Not only the Hub's own machine: a computer joined to
// another Hub has the files of the agents it runs itself, and has not
// those of the Hub.
func FilesHere(a *App, w *client.Workspace, device string) bool {
	if a == nil || w == nil {
		return false
	}
	if pl := a.Platform(); pl.Phone || pl.Browser {
		return false
	}
	if device == "" {
		device = w.Hub.Name
	}
	return IsHere(w, device)
}

// MachineHome is the home folder on a machine of the Hub (device, "" for
// the Hub's own), to show its paths as ~/…: this device's own when the
// files are here; else the one the machine reports (its folder list, read
// once); else, till then or when it may not be read, the one a path of
// it shows (/Users/<name>, /home/<name>); "" when none is known. Never
// this device's home for another machine's paths.
// Make it in the component showing the paths; it follows the workspace and
// the machine's answer.
func MachineHome(src Source, device, dir string) func() string {
	a, _ := src.loader()
	ask := func() bool {
		w := src.Workspace()
		_, ok := a.Backend().Source().(client.WorkspaceAPI)
		return ok && w != nil && !FilesHere(a, w, device) && Can(w, "full")
	}
	d := LoadLatest(src, func() (string, Fetch[string]) {
		if !ask() {
			return "", nil
		}
		return "machine-home:" + device, func(ctx context.Context, s client.Source) (string, error) {
			l, err := s.(client.WorkspaceAPI).ListDirs(ctx, device, "")
			if err != nil {
				return "", err
			}
			return l.Home, nil
		}
	})
	return func() string {
		if FilesHere(a, src.Workspace(), device) {
			if h, err := os.UserHomeDir(); err == nil && h != "/" {
				return h
			}
			return ""
		}
		if v := d.Get(); v.Err == nil && v.Value != "" && v.Value != "/" {
			return v.Value
		}
		return homeIn(dir)
	}
}

// homeIn is the home folder a path is in, by the usual places of homes
// on macOS and Linux; "" for none.
func homeIn(dir string) string {
	for _, top := range []string{"/Users/", "/home/"} {
		rest, ok := strings.CutPrefix(dir, top)
		if !ok {
			continue
		}
		name, _, _ := strings.Cut(rest, "/")
		if name != "" && name != "Shared" {
			return top + name
		}
	}
	return ""
}

// ThisMachineTag is the grey tag beside this machine's name, as the
// Hub's "Hub" tag is beside its own.
func ThisMachineTag() ui.Element { return Chip("", T("This machine")) }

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

// PermName is what a paired device may do on the Hub, in words.
func PermName(perm string) string { return wordOf(permNames, perm) }

// LinkName is how this device reaches its Hub, in words, for the Hub's
// own line (RouteName is a word among others).
func LinkName(link string) string { return wordOf(linkNames, link) }

var (
	permNames = map[string]string{"view": "View only", "approve": "Approve", "full": "Full"}
	linkNames = map[string]string{"local": "This machine", "lan": "Direct (LAN)", "private": "Private network", "direct": "Direct",
		"relay": "Through the relay", "offline": "Offline"}
)

func wordOf(names map[string]string, id string) string {
	if n, ok := names[id]; ok {
		return T(n)
	}
	return id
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
func MachineTags(w *client.Workspace, d client.Device) {
	if d.Kind == "hub" {
		Chip("", T("Hub"))
	}
	if IsThisDevice(w, d) {
		ThisMachineTag()
	}
}

// MachineChoice is a machine as a choice of a picker of what runs on one:
// its light, its name and tags (MachineTags); an offline one cannot be
// chosen.
func MachineChoice(w *client.Workspace, d client.Device) Option {
	o := Option{Value: d.ID, Label: MachineName(d.Name), Dot: Tok().Green}
	if !d.Online {
		o.Dot, o.Off, o.Hint = Tok().Text3, true, T("Offline")
	}
	if d.Kind == "hub" {
		o.Tags[0] = T("Hub")
	}
	if IsThisDevice(w, d) {
		o.Tags[1] = T("This machine")
	}
	return o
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
