package conversations

import (
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// words are what narrows the list, for a phone to say in a line.
func (f filters) words(w *client.Workspace) []string {
	var out []string
	switch f.arch {
	case "only":
		out = append(out, nui.T("Archived"))
	case "all":
		out = append(out, nui.T("Archived ones too"))
	}
	name := func(ids, label string, opts []nui.Option) {
		if ids == "" {
			return
		}
		l := strings.Split(ids, ",")
		if i := slices.IndexFunc(opts, func(o nui.Option) bool { return o.Value == l[0] }); i >= 0 && len(l) == 1 {
			out = append(out, opts[i].Label)
			return
		}
		out = append(out, label+" "+strconv.Itoa(len(l)))
	}
	if w != nil {
		name(f.project, nui.T("Project"), projectOpts(w))
		name(f.program, nui.T("Agent"), nui.ProgramOptions(w))
		name(f.device, nui.T("Machine"), nui.DeviceOptions(w))
	}
	name(f.status, "", statusOpts())
	name(f.since, "", sinceOpts())
	return out
}

func projectOpts(w *client.Workspace) []nui.Option {
	var out []nui.Option
	for _, pr := range w.Projects {
		out = append(out, nui.Option{Value: pr.ID, Label: pr.Name, Icon: "folder"})
	}
	return out
}

func statusOpts() []nui.Option {
	opts := nui.Opts("", nui.T("All"))
	for _, st := range statuses {
		opts = append(opts, nui.Option{Value: string(st), Label: nui.StatusText(st)})
	}
	return opts
}

func sinceOpts() []nui.Option {
	return nui.Opts("", nui.T("Any time"), "1d", nui.T("Last 24 hours"), "7d", nui.T("Last 7 days"), "30d", nui.T("Last 30 days"))
}

// filterBar is the dropdowns: project, agent, device, time, status. On a
// phone they are fields a finger high, one under another.
func (p *page) filterBar() {
	all := nui.T("All")
	look := func(label string) nui.DropdownOpts {
		return nui.DropdownOpts{Label: label, Placeholder: all, Small: !p.Phone, Field: p.Phone}
	}
	cell := func(e ui.Element) {
		if p.Phone {
			e.Style(s.Width(s.Fill), s.Height(nui.PhoneTap), s.FontSize(kit.PhoneTitle))
		}
	}
	one := func(part func(f *filters) *string, label string, opts []nui.Option) {
		cell(nui.Dropdown(func() string { f := p.f.Get(); return *part(&f) }, opts, look(label), func(v string) {
			p.edit(func(f *filters) { *part(f) = v })
		}))
	}
	// Project, agent and device choose several; the filter keeps them
	// comma-separated.
	several := func(part func(f *filters) *string, label string, opts func() []nui.Option) {
		cell(nui.MultiDropdown(func() []string {
			f := p.f.Get()
			if v := *part(&f); v != "" {
				return strings.Split(v, ",")
			}
			return nil
		}, opts, all, look(label), func(vs []string) { p.edit(func(f *filters) { *part(f) = strings.Join(vs, ",") }) }))
	}
	projects := nui.PickList(p.Page, projectOpts)
	programs := nui.PickList(p.Page, func(w *client.Workspace) []nui.Option {
		opts := nui.ProgramOptions(w)
		for _, r := range p.d.Value().rows { // an archived one's program may have no agent now
			opts = nui.AddOption(opts, nui.Option{Value: r.Program, Label: r.ProgramName, Logo: r.Icon})
		}
		return opts
	})
	devices := nui.PickList(p.Page, nui.DeviceOptions)
	project := func() { several(func(f *filters) *string { return &f.project }, nui.T("Project"), projects.Get) }
	program := func() { several(func(f *filters) *string { return &f.program }, nui.T("Agent"), programs.Get) }
	device := func() { several(func(f *filters) *string { return &f.device }, nui.T("Machine"), devices.Get) }
	since := func() { one(func(f *filters) *string { return &f.since }, nui.T("Time"), sinceOpts()) }
	status := func() { one(func(f *filters) *string { return &f.status }, nui.T("Status"), statusOpts()) }
	project()
	program()
	if p.Phone {
		status()
		since()
		// A phone offers the devices only where there is more than one.
		ui.Show(func() bool { return len(devices.Get()) > 1 || p.f.Get().device != "" }, device)
		return
	}
	device()
	since()
	status()
}
