// Package agents is the native Agent programs page: the coding agents on
// each machine, listed, and the one chosen in one panel: installing it,
// the model it starts with, its defaults for new conversations, its tools,
// and the rest under More. Claude Code and Codex go through the quota
// pool; any other program on its own sign-in or wired to the pool.
package agents

import (
	"encoding/json"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

func init() {
	nui.Register(nui.PageDef{Head: "agents", Title: "Agent programs", MaxWidth: 100000, View: view})
}

// fame: best known first, the order people look for them in.
var fame = []string{"claude", "codex", "antigravity", "copilot", "cursor", "gemini", "opencode", "kimi", "qwen", "cline", "grok", "goose",
	"droid", "devin", "kiro", "hermes", "openclaw", "pi", "omp", "qoder", "qodercn", "kilo", "mimo", "codebuddy", "auggie", "vibe", "crush", "dsh", "mcode", "codewhale"}

func rank(id string) int {
	if i := slices.Index(fame, id); i >= 0 {
		return i
	}
	return len(fame)
}

// place is the machine whose programs show.
type place struct {
	dev  client.Device
	ok   bool // false: the Hub said no machines
	here bool // the Hub, whose programs have settings; without a list these are its
}

// on is the machine's id for an install: "" the Hub, else the node's.
func (m place) on() string {
	if m.here {
		return ""
	}
	return m.dev.ID
}

// page is the page while it shows.
type page struct {
	*nui.Page
	at    *ui.Memo[place]
	progs *ui.Memo[[]client.Program] // that machine's, in order
}

func (p *page) full() bool { return nui.Can(p.Workspace(), "full") }

// chosen is the program whose panel shows; named: the address named it.
func (p *page) chosen() (pr client.Program, named bool) {
	return selected(p.Query("program"), p.progs.Get())
}

// The page (PLAN-0.0.23 E1, layout A): the programs of one machine listed
// on the left, every one of them, installed or not; the one chosen
// (?program=) has its one panel on the right. A phone lists them, and a
// program opens its own page (/agents?program=id) with the panel.
func view(np *nui.Page) {
	picked := pickedMachine(np.App)
	p := &page{Page: np}
	p.at = nui.PickList(np, func(w *client.Workspace) place {
		d, ok := shownMachine(picked.Get(), machines(w))
		return place{d, ok, !ok || onHub(d)}
	})
	p.progs = nui.PickList(np, func(w *client.Workspace) []client.Program {
		if at := p.at.Get(); at.ok {
			return sorted(programsOn(w, at.dev))
		}
		return sorted(w.Programs)
	})
	ui.Column().Children(p.draw)
}

func (p *page) draw() {
	np := p.Page
	if p.Phone {
		ui.Show(func() bool { _, named := p.chosen(); return named }, func() {
			// A program's own page: the panel from top to bottom.
			nui.PhoneTitle(np, func() string {
				pr, _ := p.chosen()
				if p.Query("part") == "more" {
					return pr.Name + " · " + nui.T("More")
				}
				return pr.Name
			})
			p.panel()
		}, func() {
			nui.PhoneTitle(np, nui.T("Agent programs"))
			ui.Show(func() bool { return p.at.Get().ok }, func() { ui.Row().Style(s.Margin(0, 0, 10, 0)).Children(p.machinePicker) })
			p.body(func() { p.list(0) })
		})
		return
	}
	// The explanation is the title's hover tip (SPEC §11.3).
	nui.PageHeadTip(nui.T("Agent programs"), nui.T("Coding agents on each machine and how each starts"), nil, func() {
		ui.Show(func() bool { return p.at.Get().ok }, p.machinePicker)
	})
	p.body(func() {
		// Side by side; one under the other where the page is narrow.
		both := ui.Row().Style(s.Gap(14), s.Align(s.Start), s.MinWidth(0))
		room := np.Room(both, 0)
		narrow := func() bool { r := room(); return r > 0 && r <= 760 }
		both.Style(s.When(narrow, s.Direction(s.Vertical), s.Align(s.Stretch))).Children(func() {
			ui.DynamicOn(narrow, func(narrow bool) {
				if narrow {
					p.list(0)
				} else {
					p.list(300)
				}
			})
			kit.Card().Style(s.Grow(1), s.MinWidth(0), s.Padding(4, 18), s.Gap(0)).Children(p.panel)
		})
	})
}

// body is what is under the head: the programs, or why there are none.
func (p *page) body(programs func()) {
	ui.DynamicOn(func() string {
		at := p.at.Get()
		switch {
		case p.Workspace() == nil:
			return "loading"
		case !at.here && len(at.dev.Installs)+len(at.dev.Programs) == 0:
			return "silent"
		case len(p.progs.Get()) == 0:
			return "none"
		}
		return ""
	}, func(why string) {
		switch why {
		case "loading":
			nui.Loading()
		case "silent":
			nui.Empty(nui.T("It has not reported its programs yet"), nil)
		case "none":
			nui.Empty(nui.T("No agent programs found"), func() {
				ui.Text(nui.T("Install a coding agent and it shows up here")).Style(s.TextAlign(s.Center))
			})
		default:
			programs()
		}
	})
}

// sorted is progs installed first, then the rest; each in the usual order.
func sorted(progs []client.Program) []client.Program {
	progs = slices.Clone(progs)
	slices.SortStableFunc(progs, func(a, b client.Program) int {
		if a.Installed != b.Installed {
			if a.Installed {
				return -1
			}
			return 1
		}
		if d := rank(a.ID) - rank(b.ID); d != 0 {
			return d
		}
		return strings.Compare(a.ID, b.ID)
	})
	return progs
}

// selected is the program whose panel shows: the one the page's address
// names (?program=id), else the first. chosen says the address named it.
func selected(id string, progs []client.Program) (client.Program, bool) {
	if id != "" {
		if i := slices.IndexFunc(progs, func(pr client.Program) bool { return pr.ID == id }); i >= 0 {
			return progs[i], true
		}
	}
	if len(progs) == 0 {
		return client.Program{}, false
	}
	return progs[0], false
}

// listed is a program as its row says it.
type listed struct {
	id, name, icon, version, latest string
	installed, pool                 bool
}

// list is the programs in a card, width wide (0: as wide as there is).
func (p *page) list(width float32) {
	l := kit.Card().Style(s.Padding(0), s.Gap(0), s.NoShrink(true)).Dividers(s.Rule{Width: 1, Color: nui.Tok().Hairline})
	if width > 0 {
		l.Style(s.Width(width))
	}
	l.Children(func() {
		ui.For(func() []listed {
			var out []listed
			for _, pr := range p.progs.Get() {
				x := listed{id: pr.ID, name: pr.Name, icon: pr.Icon, version: pr.Version, installed: pr.Installed, pool: pr.Installed && p.at.Get().here && client.RoutesByModel(pr.ID)}
				if x.version == "" {
					x.version = "—"
				}
				if pr.OutOfDate() || newer(pr) {
					x.latest = pr.Latest
				}
				out = append(out, x)
			}
			return out
		}, func(x listed) string { return x.id }, p.row)
	})
}

// newer: there is a newer version than this machine has.
func newer(pr client.Program) bool {
	return pr.Latest != "" && pr.Version != "" && pr.Latest != pr.Version
}

// row is one program in the list: its logo and name, its version (or Not
// installed, a dot when there is a newer one) and, for Claude Code and
// Codex, the quota pool they always go through. It chooses the program.
func (p *page) row(x listed) {
	k := nui.Tok()
	on := func() bool { pr, _ := p.chosen(); return !p.Phone && pr.ID == x.id }
	ui.ButtonBase().Style(s.Padding(0, 12), s.Gap(10), s.MinHeight(46), s.Justify(s.Start), s.Align(s.Center), s.Hover(s.Background(k.Hover)),
		s.When(on, s.Background(k.AccentSoft), s.Hover(s.Background(k.AccentSoft)))).Label(x.name).AccessSelected(on).
		OnClick(func() {
			if p.Phone {
				p.Go("/agents?program=" + x.id)
			} else {
				p.Replace("/agents?program=" + x.id)
			}
		}).Children(func() {
		small := s.Of(s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.SingleLine(true), s.NoShrink(true))
		nui.Logo(x.icon, x.name, 20)
		ui.Text(x.name).Style(s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0))
		if x.pool {
			nui.Chip("", nui.T("Quota pool")).Style(s.NoShrink(true)) // Claude Code and Codex always (0.0.23)
		}
		if !x.installed {
			ui.Text(nui.T("Not installed")).Style(small)
		} else {
			ui.Text(x.version).Style(small, s.Font(nui.Mono))
			if x.latest != "" {
				nui.Dot(k.Orange, 6).Tooltip(nui.T("{0} available", x.latest))
			}
		}
		if p.Phone {
			nui.Icon("chevron.right", 13).Style(s.TextColor(k.Text3))
		}
	})
}

// limitLine says in one line what a program does under Paddock: one
// plain sentence when it cannot be run as a session here (its own app,
// its own sign-in); else, from what it was seen doing (Program.Can),
// what it can do and then what it cannot ("Conversations · Approvals ·
// Team tools · MCP; no model switch"). The tooltip adds the version it
// was checked at.
func limitLine(pr client.Program) (line, tip string) {
	switch {
	case pr.GatewayOnly:
		l := nui.T("Wired to the pool; use it from its own app, not as a session here")
		return l, l
	case pr.SignIn != "":
		l := nui.T("Needs {0}", nui.T(pr.SignIn))
		return l, l
	case pr.Can == nil:
		var l string
		switch {
		case pr.NoMCP:
			l = nui.T("No team tools: it refuses MCP servers")
		case pr.NoAsk:
			l = nui.T("Changes files without asking: it has no ask-first mode")
		default:
			// never run as a conversation here (docs/AGENTS.md "未验证")
			l = nui.T("Unverified: not yet run in Paddock")
		}
		return l, l
	}
	cn := pr.Can
	var has, not []string
	for _, a := range []struct {
		ok    bool
		label string
	}{
		{cn.Sessions, "Conversations"}, {cn.Approvals, "Approvals"}, {cn.Diffs, "Diffs"}, {cn.ModelSwitch, "Model switch"},
		{cn.TeamTools, "Team tools"}, {cn.LibraryMCP, "MCP"}, {cn.Skills, "Skills"},
	} {
		switch {
		case a.ok:
			has = append(has, nui.T(a.label))
		case cn.Sessions || a.label == "Conversations" || a.label == "Skills":
			// a program run only for wiring misses nothing a conversation has
			not = append(not, nui.T(a.label))
		}
	}
	if cn.EditsAsk {
		// it asks before each edit even where edits are allowed (Pi)
		not = append(not, nui.T("Auto-allow edits"))
	}
	// The row says only what is missing (SPEC §11.3: a status, not a list);
	// what it does, and the version that showed it, is the tooltip. A
	// program that does all of it has no line.
	full := nui.T("All of it: {0}", strings.Join(has, " · "))
	if len(not) > 0 {
		line = nui.T("no {0}", strings.Join(not, nui.T(", ")))
		full = line
		if len(has) > 0 {
			full = nui.T("{0}; {1}", line, strings.Join(has, " · "))
		}
	}
	return line, nui.T("{0} (checked with {1})", full, cn.Verified)
}

// keyOf is a value as text, to tell when it changed.
func keyOf(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
