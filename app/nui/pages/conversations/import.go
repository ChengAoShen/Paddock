package conversations

import (
	"context"
	"errors"
	"path"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The import dialog: the conversations in the agents' own local histories
// (Claude Code's, Codex's…) that are not here yet, picked and imported as
// independent conversations.

const importable = "convs:importable"

// importer is the dialog while it is open.
type importer struct {
	p    *page
	open *ui.Signal[bool]
	d    *nui.Loaded[[]client.ImportCandidate]
	pick *ui.Signal[map[string]bool]
	busy *ui.Signal[bool]
	// done of total chosen conversations are through (the import runs a
	// batch at a time); err and stopped say how a failed one ended.
	at           *ui.Signal[[2]int]
	err, stopped *ui.Signal[string]
	cancel       context.CancelFunc
}

// openImport opens it.
func (p *page) openImport() {
	p.App.Reload(importable) // read again
	p.OpenDialog(func(open *ui.Signal[bool]) {
		m := &importer{p: p, open: open, pick: ui.NewSignalFunc(map[string]bool{}, nil), busy: ui.NewSignal(false), at: ui.NewSignal([2]int{}),
			err: ui.NewSignal(""), stopped: ui.NewSignal(""),
			d: nui.Load(p.App, importable, func(ctx context.Context, src client.Source) ([]client.ImportCandidate, error) {
				cv, ok := src.(client.WorkspaceAPI)
				if !ok {
					return nil, client.ErrUnsupported
				}
				return cv.Importable(ctx)
			})}
		ui.OnCleanup(func() {
			if m.cancel != nil {
				m.cancel() // what is imported stays; the rest is not tried
			}
		})
		nui.Modal(open, nui.T("Import external conversations"), 640, func(func()) { m.body() }, m.foot,
			nui.Busy(func() bool { return m.busy.Get() || m.chosen() > 0 }))
	})
}

func (m *importer) list() []client.ImportCandidate { return m.d.Value() }

// chosen is how many of the list are ticked: what an earlier batch
// imported is gone from it.
func (m *importer) chosen() int {
	n, pick := 0, m.pick.Get()
	for _, c := range m.list() {
		if pick[c.ID] {
			n++
		}
	}
	return n
}

func (m *importer) tick(on bool, ids ...string) {
	next := map[string]bool{}
	for id, v := range m.pick.Peek() {
		next[id] = v
	}
	for _, id := range ids {
		next[id] = on
	}
	m.pick.Set(next)
}

// wrong is what went wrong: the last import, or reading the list.
func (m *importer) wrong() string {
	if e := m.err.Get(); e != "" {
		return e
	}
	d := m.d.Get()
	switch {
	case !d.Ready || d.Err == nil:
		return ""
	case strings.Contains(strings.ToLower(d.Err.Error()), "not supported"):
		return nui.T("This Hub cannot import conversations yet.")
	}
	return nui.ErrText(d.Err)
}

func (m *importer) body() {
	k := nui.Tok()
	// What the person must see comes first: the list below may be long.
	ui.Show(func() bool { return m.busy.Get() && m.at.Get()[1] > 0 }, func() {
		nui.Faint(func() string { at := m.at.Get(); return nui.T("Imported {0} of {1}", at[0], at[1]) })
	}, func() {
		nui.ShownLine(m.stopped.Get, nil, s.TextColor(k.Text))
		ui.Show(func() bool { return m.wrong() != "" }, func() { nui.ErrorText(m.wrong) })
	})
	// A remote Hub reads its own machine's histories, not this computer's.
	if src := m.p.App.Backend().Source(); src != nil && src.Kind() == "hub" {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			nui.Icon("circle.hexagongrid", 13).Style(s.TextColor(k.Text3))
			nui.Faint(func() string {
				name := nui.T("the Hub")
				if w := m.p.Workspace(); w != nil && w.Hub.Name != "" {
					name = w.Hub.Name
				}
				return nui.T("Conversations found on {0}", name)
			})
		})
	}
	ui.Show(m.d.Ready, func() {
		ui.Show(func() bool { return len(m.list()) == 0 && m.wrong() == "" }, func() {
			nui.Empty(nui.T("Nothing new to import"), func() { ui.Text(nui.T("Every conversation found is already here.")) })
		}, func() {
			ui.Column().Style(s.Gap(4)).Children(func() {
				ui.For(m.list, func(c client.ImportCandidate) string { return c.ID }, m.row)
			})
		})
	}, func() { nui.Faint(nui.T("Looking for conversations…")) })
}

func (m *importer) row(c client.ImportCandidate) {
	k := nui.Tok()
	on := func() bool { return m.pick.Get()[c.ID] }
	flip := func() { m.tick(!m.pick.Peek()[c.ID], c.ID) }
	project := nui.Pick(m.p.Page, func(w *client.Workspace) string {
		if i := slices.IndexFunc(w.Projects, func(pr client.Project) bool { return pr.ID == c.Project && c.Project != "" }); i >= 0 {
			return w.Projects[i].Name
		}
		return nui.T("New project {0}", path.Base(c.Dir))
	})
	ui.ButtonBase().Style(s.Padding(8, 10), s.Gap(10), s.Radius(nui.RTile), s.Justify(s.Start), s.Align(s.Center), s.BorderWidth(1), s.BorderColor(k.Hairline), s.Hover(s.Background(k.Hover)),
		s.When(on, s.Background(k.AccentSoft), s.BorderColor(k.AccentLine), s.Hover(s.Background(k.AccentSoft)))).OnClick(flip).Children(func() {
		nui.CheckBox(on, c.Title, func(bool) { flip() })
		nui.Mark(c.Icon, c.ProgramName, 26)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			ui.Text(c.Title).Style(s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true))
			meta := c.ProgramName
			if c.Model != "" {
				meta += " · " + c.Model
			}
			if c.Messages > 0 { // the Hub lists files, not their messages: none said is not "0 msgs"
				meta += " · " + nui.T("{0} msgs", c.Messages)
			}
			nui.Faint(meta + " · " + nui.Bytes(c.Size) + " · " + nui.AgoText(c.Updated)).Style(s.SingleLine(true))
			nui.Faint(c.Path).Style(s.Font(nui.Mono), s.SingleLine(true)).Tooltip(c.Path)
		})
		kit.Chip(project).Style(s.NoShrink(true), s.MaxWidth(180)).Tooltip(c.Dir)
	})
}

func (m *importer) foot(done func()) {
	ui.Show(func() bool { return len(m.list()) > 1 }, func() {
		all := func() bool { return m.chosen() == len(m.list()) }
		nui.Btn(func() string {
			if all() {
				return nui.T("Select none")
			}
			return nui.T("Select all")
		}, "", nui.BtnGhost, nui.BtnMd).OnClick(func() {
			var ids []string
			for _, c := range m.list() {
				ids = append(ids, c.ID)
			}
			m.tick(!all(), ids...)
		})
	})
	ui.Spacer()
	nui.DialogFoot(func() string {
		if n := m.chosen(); n > 0 {
			return nui.T("Import {0}", n)
		}
		return nui.T("Import")
	}, nui.BtnPrimary, func() bool { return m.busy.Get() || m.chosen() == 0 }, m.run)(done)
}

// run imports what is ticked.
func (m *importer) run() {
	var ids []string
	for _, c := range m.list() {
		if m.pick.Peek()[c.ID] {
			ids = append(ids, c.ID)
		}
	}
	m.busy.Set(true)
	m.err.Set("")
	m.stopped.Set("")
	m.at.Set([2]int{0, len(ids)})
	a, st := m.p.App, m.p.state
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	var got []string
	var failed error
	a.Do(func(_ context.Context, src client.Source) error {
		// The error shows in the dialog, not as a toast.
		got, failed = runImport(ctx, src, ids, func(done, total int) { a.Update(func() { m.at.Set([2]int{done, total}) }) })
		return nil
	}, func() {
		cancel()
		if len(got) > 0 { // kept even when a later batch failed
			st.imported.Set(append(slices.Clone(st.imported.Peek()), got...))
		}
		m.busy.Set(false)
		if failed == nil {
			m.open.Set(false)
			return
		}
		cause, stopped := importFailure(failed, len(got), len(ids))
		m.err.Set(cause)
		m.stopped.Set(stopped)
		a.Reload(importable) // what was imported leaves the list
	})
}

// runImport imports ids, a batch at a time where the source can say how far
// it is. What was imported before a failure is returned with it.
func runImport(ctx context.Context, src client.Source, ids []string, progress client.ImportProgress) ([]string, error) {
	if b, ok := src.(client.WorkspaceAPI); ok {
		return b.ImportBatched(ctx, ids, progress)
	}
	return nil, client.ErrUnsupported
}

// importFailure is what the dialog says of an import that failed: the
// cause, and (when some were imported before it) how far it got and that
// they stay.
func importFailure(err error, got, total int) (cause, stopped string) {
	cause = nui.ErrText(err)
	var st *client.ImportStopped
	if errors.As(err, &st) {
		got, total = st.Imported, st.Total
	}
	if got > 0 {
		stopped = nui.T("Imported {0} of {1} before it stopped. They stay imported; select the rest to try again.", got, total)
	}
	return cause, stopped
}
