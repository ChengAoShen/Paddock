package library

import (
	"context"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// Importing MCP servers and skills into the library, in three steps: where
// from (importways.go), the plan, a dry run that says per item what
// importing would do and what it runs, needs and reaches, to pick from
// (importplan.go), and what was imported.

// importer is the import dialog while it is open.
type importer struct {
	p    *nui.Page
	kind *ui.Signal[string] // mcp | skill
	ways map[string]*ui.Signal[string]
	// what was typed for each way
	text, name, path, url, urlName, transport, git, ref, sub, agent *ui.Signal[string]
	zipErr                                                          *ui.Signal[string]

	src     *ui.Signal[*client.ImportSource]
	plan    *ui.Signal[*client.ImportPlan] // of src; nil until a preview
	refs    *ui.Signal[bool]               // secrets become variables
	picked  *ui.Signal[map[string]bool]
	details *ui.Signal[string] // the item whose details show
	busy    *ui.Signal[bool]
	err     *ui.Signal[string]
	done    *ui.Signal[*client.ImportPlan]
	synced  *ui.Signal[*client.SyncReport]
	gen     int // an answer for an older one is dropped
	close   func()
}

func newImporter(p *nui.Page, kind string) *importer {
	str := func() *ui.Signal[string] { return ui.NewSignal("") }
	return &importer{p: p, kind: ui.NewSignal(kind), ways: map[string]*ui.Signal[string]{"mcp": ui.NewSignal("text"), "skill": ui.NewSignal("folder")},
		text: str(), name: str(), path: str(), url: str(), urlName: str(), transport: str(), git: str(), ref: str(), sub: str(), agent: ui.NewSignal("all"), zipErr: str(),
		src: ui.NewSignal[*client.ImportSource](nil), plan: ui.NewSignal[*client.ImportPlan](nil), refs: ui.NewSignal(false),
		picked: ui.NewSignalFunc(map[string]bool{}, nil), details: str(), busy: ui.NewSignal(false), err: str(),
		done: ui.NewSignal[*client.ImportPlan](nil), synced: ui.NewSignal[*client.SyncReport](nil)}
}

// The dialog's steps.
const (
	stepFrom = "from"
	stepPlan = "plan"
	stepDone = "done"
)

func (m *importer) step() string {
	switch {
	case m.done.Get() != nil:
		return stepDone
	case m.plan.Get() != nil:
		return stepPlan
	}
	return stepFrom
}

// openImport opens the dialog for servers ("mcp") or skills ("skill").
func openImport(p *nui.Page, kind string) {
	p.OpenDialog(func(open *ui.Signal[bool]) {
		m := newImporter(p, kind)
		m.close = func() { open.Set(false) }
		ui.OnCleanup(func() { m.gen++ })
		// a plan to apply, a run under way or typed text is not lost to a
		// stray click
		busy := func() bool {
			return m.busy.Get() || m.step() == stepPlan || m.step() == stepFrom && m.text.Get()+m.path.Get()+m.url.Get()+m.git.Get() != ""
		}
		nui.Modal(open, func() string {
			switch m.step() {
			case stepDone:
				return nui.T("Imported")
			case stepPlan:
				return sourceLabel(m.src.Get())
			}
			return nui.T("Import into the library")
		}, 720, func(func()) {
			ui.DynamicOn(m.step, func(step string) {
				switch step {
				case stepDone:
					m.doneView()
				case stepPlan:
					m.planView()
				default:
					m.fromView()
				}
			})
			ui.Show(func() bool { return m.err.Get() != "" }, func() { nui.ErrorText(m.err) })
		}, func(func()) {
			ui.DynamicOn(m.step, func(step string) {
				switch step {
				case stepDone:
					m.doneFoot()
				case stepPlan:
					m.planFoot()
				default:
					m.fromFoot()
				}
			})
		}, nui.Busy(busy))
	})
}

// run does an import step off the main thread; then runs with its answer.
func (m *importer) run(do func(ctx context.Context, li client.LibraryAPI) (func(), error)) {
	m.busy.Set(true)
	m.err.Set("")
	gen, src, a := m.gen, m.p.App.Backend().Source(), m.p.App
	a.Background(func() {
		err := client.ErrUnsupported
		var then func()
		if li, ok := src.(client.LibraryAPI); ok {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			then, err = do(ctx, li)
			cancel()
		}
		a.Update(func() {
			if gen != m.gen {
				return
			}
			m.busy.Set(false)
			if err != nil {
				m.err.Set(nui.AgentdText(nui.ErrText(err)))
			} else if then != nil {
				then()
			}
		})
	})
}

// preview plans an import of src; what is new is picked.
func (m *importer) preview(src client.ImportSource, refs bool) {
	src.Skills = m.kind.Peek() == "skill"
	m.run(func(ctx context.Context, li client.LibraryAPI) (func(), error) {
		plan, err := li.PreviewImport(ctx, src, client.ImportOptions{EnvRefs: refs})
		if err != nil || plan == nil {
			return nil, err
		}
		return func() {
			picked := map[string]bool{}
			for _, it := range itemsOf(plan, src.Skills) {
				if it.action == "add" {
					picked[it.name] = true
				}
			}
			m.picked.Set(picked)
			m.refs.Set(refs)
			m.src.Set(&src)
			m.plan.Set(plan)
		}, nil
	})
}

func (m *importer) apply() {
	src, refs, replace := *m.src.Peek(), m.refs.Peek(), false
	var only []string
	for _, it := range m.items(m.plan.Peek()) {
		if m.picked.Peek()[it.name] {
			only = append(only, it.name)
			replace = replace || it.action == "conflict"
		}
	}
	m.run(func(ctx context.Context, li client.LibraryAPI) (func(), error) {
		plan, err := li.ImportLibrary(ctx, src, client.ImportOptions{Only: only, Replace: replace, EnvRefs: refs})
		if err != nil {
			return nil, err
		}
		if plan == nil {
			plan = &client.ImportPlan{}
		}
		return func() {
			m.synced.Set(plan.Sync)
			m.done.Set(plan)
			m.p.App.Refresh()
		}, nil
	})
}

func (m *importer) sync() {
	m.run(func(ctx context.Context, li client.LibraryAPI) (func(), error) {
		r, err := li.SyncLibrary(ctx, false, nil)
		if err != nil {
			return nil, err
		}
		if r == nil {
			r = &client.SyncReport{}
		}
		return func() { m.synced.Set(r); m.p.App.Refresh() }, nil
	})
}

// back goes to where it is from, what was typed there kept.
func (m *importer) back() {
	m.gen++
	m.busy.Set(false)
	m.err.Set("")
	m.plan.Set(nil)
}

func sourceLabel(src *client.ImportSource) string {
	if src == nil {
		return ""
	}
	switch src.Kind {
	case "text":
		return nui.T("Pasted config")
	case "zip":
		if src.Name != "" {
			return src.Name
		}
		return "zip"
	case "agents":
		if len(src.Agents) == 0 || src.Agents[0] == "all" {
			return nui.T("All agents")
		}
		return joined(src.Agents)
	}
	return src.Text
}

// ── What was imported ───────────────────────────────────────

// imported are the items the import added or replaced.
func (m *importer) imported() []string {
	var out []string
	for _, it := range m.items(m.done.Get()) {
		if it.action == "add" || it.action == "replace" {
			out = append(out, it.name)
		}
	}
	return out
}

func (m *importer) doneView() {
	k := nui.Tok()
	ui.Column().Style(s.Align(s.Center), s.Gap(10), s.Padding(36, 0, 24, 0)).Children(func() {
		nui.Icon("check", 22).Style(s.TextColor(k.GreenFG))
		ui.Text(func() string {
			if l := m.imported(); len(l) == 1 {
				return nui.T("Imported {0}", l[0])
			} else {
				return nui.T("Imported {0} items", len(l))
			}
		}).Style(s.FontWeight(600), s.TextColor(k.Text))
		ui.Text(func() string {
			switch r := m.synced.Get(); {
			case r == nil:
				return nui.T("Agents get it on the next sync")
			case len(r.Changes) > 0:
				return nui.T("Synced to the agents: {0} changes", len(r.Changes))
			}
			return nui.T("The agents already have everything")
		}).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2))
		problems(func() []string {
			var out []string
			if d := m.done.Get(); d != nil {
				out = append(out, d.Problems...)
			}
			if r := m.synced.Get(); r != nil {
				out = append(out, r.Problems...)
			}
			return out
		})
	})
}

// problems are the Hub's words on what went wrong, a line each.
func problems(list func() []string) {
	ui.DynamicOnFunc(list, func(l []string) {
		for _, text := range l {
			ui.Text(nui.AgentdText(text)).Style(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().OrangeFG))
		}
	}, nil)
}

func (m *importer) doneFoot() {
	ui.Show(func() bool { return m.synced.Get() == nil && len(m.imported()) > 0 }, func() {
		nui.Btn(nui.T("Sync to agents"), "loop", nui.BtnDefault, nui.BtnMd).Disabled(m.busy).OnClick(m.sync)
	})
	nui.Btn(nui.T("Done"), "", nui.BtnPrimary, nui.BtnMd).OnClick(m.close)
}
