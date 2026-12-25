package nui

import (
	"cmp"
	"slices"
	"strings"

	"paddock/app/client"
)

// ProgramOptions are the agent programs that have a conversation, by name,
// for a filter.
func ProgramOptions(w *client.Workspace) []Option {
	var out []Option
	for _, a := range w.Agents {
		out = AddOption(out, Option{Value: a.Program, Label: a.ProgramName, Logo: a.Icon})
	}
	return out
}

// DeviceOptions are the machines agents run on or may (an agent that names
// none is on the Hub's; a phone or another computer's app runs none), by
// name, for a filter.
func DeviceOptions(w *client.Workspace) []Option {
	var out []Option
	for _, a := range w.Agents {
		out = AddOption(out, MachineOption(w, cmp.Or(a.Device, w.Hub.Name)))
	}
	for _, d := range w.Devices {
		if d.Kind != "phone" && d.Kind != "desktop" {
			out = AddOption(out, MachineOption(w, d.Name))
		}
	}
	return out
}

// AddOption puts o in opts at its place by name, unless its value is there
// already or is "".
func AddOption(opts []Option, o Option) []Option {
	if o.Value == "" || slices.ContainsFunc(opts, func(x Option) bool { return x.Value == o.Value }) {
		return opts
	}
	o.Label = cmp.Or(o.Label, o.Value)
	i, _ := slices.BinarySearchFunc(opts, o, func(a, b Option) int { return strings.Compare(a.Label, b.Label) })
	return slices.Insert(opts, i, o)
}
