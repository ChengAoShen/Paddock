// Package agents is the native Agent programs page: the coding agents on
// each machine, listed, and the one chosen in one panel: installing it,
// the model it starts with, its defaults for new conversations, its tools,
// and the rest under More. Claude Code and Codex go through the quota
// pool; any other program on its own sign-in or wired to the pool.
package agents

import (
	"context"
	"slices"
	"strings"
	"time"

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

type state struct {
	jobs   map[string]*job
	errs   map[string]string  // the panel's errors, by program
	drafts map[string]*draft  // the settings being edited, by program
	groups map[string]bool    // the panel's folds, as left (kept between launches)
	edit   map[string]bool    // the tool lines open for editing ("claude/allow")
	wiring map[string]*wiring // how each program is set up (AgentSetup), loaded when its panel shows
	setup  string             // the program being set up
	sheet  setupSheet
}

// stateOf is the page's state, kept for the app's run: an install or a
// save goes on while another page shows.
func stateOf(a *nui.App) *state {
	return nui.StateOf(a, "agents.page", func() *state {
		return &state{jobs: map[string]*job{}, errs: map[string]string{}, drafts: map[string]*draft{}, edit: map[string]bool{}, wiring: map[string]*wiring{}}
	})
}

// installPoll is how often a running install is asked how it goes.
const installPoll = 1500 * time.Millisecond

// job is an install followed until it ends (InstallButton).
type job struct {
	running, ok bool
	log, err    string
}

// The page (PLAN-0.0.23 E1, layout A): the programs of one machine listed
// on the left, every one of them, installed or not; the one chosen
// (?program=) has its one panel on the right. A phone lists them, and a
// program opens its own page (/agents?program=id) with the panel.
func view(c *ui.Context, p *nui.Page) {
	st := stateOf(p.App)
	w := p.Workspace()
	ui.Column(c).Children(func() {
		// The programs of one machine, chosen at the top right.
		var ms []client.Device
		if w != nil {
			ms = machines(w)
		}
		cur, haveMachine := shownMachine(p.App, ms)
		// Without a list of machines these are the Hub's.
		here := onHub(cur) || !haveMachine
		var progs []client.Program
		if w != nil {
			progs = sorted(w.Programs)
			if haveMachine {
				progs = sorted(programsOn(w, cur))
			}
		}
		m := onMachine{ms: ms, cur: cur, here: here}
		sel, chosen := selected(p.Query("program"), progs)
		if p.Phone && chosen {
			// A program's own page: the panel from top to bottom.
			nui.PhoneTitle(c, p, sel.Name)
			panel(c, p, st, w, sel, m)
			setupDialog(c, p, st, w)
			saveOthers(c, p, st, w, sel.ID)
			return
		}
		picker := func() {
			if haveMachine {
				machinePicker(c, p.App, ms, cur)
			}
		}
		if p.Phone {
			nui.PhoneTitle(c, p, nui.T("Agent programs"))
			if haveMachine {
				ui.Row(c).Margin(0, 0, 10, 0).Children(picker)
			}
		} else {
			// The explanation is the head's hover tip (SPEC §11.3).
			nui.PageHead(c, nui.T("Agent programs"), "", picker).Tooltip(nui.T("Coding agents on each machine and how each starts"))
		}
		if w == nil {
			nui.Loading(c)
			return
		}
		if !here && len(cur.Installs)+len(cur.Programs) == 0 {
			nui.Empty(c, nui.T("It has not reported its programs yet"), nil)
			return
		}
		if len(progs) == 0 {
			nui.Empty(c, nui.T("No agent programs found"), func() {
				ui.Text(c, nui.T("Install a coding agent and it shows up here")).TextAlign(ui.Center)
			})
			return
		}
		list := func(width float32) {
			l := kit.Card(c).Padding(0).Gap(0).Dividers(1, nui.Tok(c).Hairline).Shrink(0)
			if width > 0 {
				l.Width(width)
			}
			l.Children(func() {
				for _, pr := range progs {
					listRow(c.Key(pr.ID+"@"+pr.Device), p, w, pr, m, !p.Phone && pr.ID == sel.ID)
				}
			})
		}
		if p.Phone {
			list(0)
			saveOthers(c, p, st, w, "")
			return
		}
		// Side by side; one under the other where the page is narrow.
		both := ui.Row(c).Gap(14).AlignItems(ui.Start).MinWidth(0)
		r := nui.Room(both, "programs", 0)
		narrow := r > 0 && r <= 760
		if narrow {
			both.Column().AlignItems(ui.Stretch)
		}
		both.Children(func() {
			if narrow {
				list(0)
			} else {
				list(300)
			}
			kit.Card(c.Key("panel")).Grow(1).MinWidth(0).Padding(4, 18).Gap(0).Children(func() {
				panel(c, p, st, w, sel, m)
			})
		})
		setupDialog(c, p, st, w)
		saveOthers(c, p, st, w, sel.ID)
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

// onMachine is the machine a row is shown for: the machines, the one
// shown, and whether it is the Hub (whose programs have settings).
type onMachine struct {
	ms   []client.Device
	cur  client.Device
	here bool
}

// dev is the machine's id for an install: "" the Hub, else the node's.
func (m onMachine) dev() string {
	if m.here {
		return ""
	}
	return m.cur.ID
}

// listRow is one program in the list: its logo and name, its version (or
// Not installed, a dot when there is a newer one) and, for Claude Code and
// Codex, the quota pool they always go through. It chooses the program.
func listRow(c *ui.Context, p *nui.Page, w *client.Workspace, pr client.Program, m onMachine, on bool) {
	k := nui.Tok(c)
	r := ui.ButtonBase(c).Padding(0, 12).Gap(10).MinHeight(46).Justify(ui.Start).AlignItems(ui.Center).Label(pr.Name).AccessSelected(on)
	if on {
		r.Background(k.AccentSoft)
	} else if r.Hovered() {
		r.Background(k.Hover)
	}
	if r.Clicked() {
		if p.Phone {
			p.Go("/agents?program=" + pr.ID)
		} else {
			p.Replace("/agents?program=" + pr.ID)
		}
	}
	r.Children(func() {
		nui.Logo(c, pr.Icon, pr.Name, 20)
		ui.Text(c, pr.Name).FontWeight(600).TextColor(k.Text).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		if pr.Installed && m.here && client.RoutesByModel(pr.ID) {
			nui.Chip(c, "", nui.T("Quota pool")).Shrink(0) // Claude Code and Codex always (0.0.23)
		}
		switch {
		case !pr.Installed:
			ui.Text(c, nui.T("Not installed")).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Shrink(0)
		default:
			v := pr.Version
			if v == "" {
				v = "—"
			}
			ui.Text(c, v).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Shrink(0)
			if pr.OutOfDate() || pr.Latest != "" && pr.Version != "" && pr.Latest != pr.Version {
				nui.Dot(c, k.Orange, 6).Tooltip(nui.T("{0} available", pr.Latest))
			}
		}
		if p.Phone {
			nui.Icon(c, "chevron.right", 13).TextColor(k.Text3)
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

// can is lib.ts's can: what this device may do on the Hub.
func can(w *client.Workspace, need string) bool {
	rank := map[string]int{"view": 1, "approve": 2, "full": 3}
	p := "full"
	if w != nil && w.Hub.Perm != "" {
		p = w.Hub.Perm
	}
	return rank[p] >= rank[need]
}

// installButton installs an agent program with one click and follows it
// until it is done (InstallButton). dev is the machine: "" the Hub, else
// a node's Device.ID (the machine picked), installed through the Hub.
func installButton(c *ui.Context, p *nui.Page, st *state, pr client.Program, dev string, update, disabled bool) {
	k := nui.Tok(c)
	key := pr.ID
	if dev != "" {
		key = dev + "/" + pr.ID
	}
	j := st.jobs[key]
	tail := ""
	if j != nil {
		lines := strings.Split(strings.TrimSpace(j.log), "\n")
		if len(lines) > 6 {
			lines = lines[len(lines)-6:]
		}
		tail = strings.Join(lines, "\n")
	}
	start := func() {
		id := pr.ID
		nj := &job{running: true}
		st.jobs[key] = nj
		src := p.App.Backend().Source()
		go func() {
			fail := func(err error) {
				p.App.Update(func() { nj.running, nj.err = false, nui.ErrText(err) })
			}
			// The Hub's own install is the one every Hub has; a node's
			// goes through the Hub to that machine.
			install, status := func() (*client.AgentInstall, error) { return nil, client.ErrUnsupported }, func() (*client.AgentInstall, error) { return nil, client.ErrUnsupported }
			if in, ok := src.(client.LocalAgents); ok && dev == "" {
				install = func() (*client.AgentInstall, error) { return in.InstallAgent(context.Background(), id) }
				status = func() (*client.AgentInstall, error) { return in.AgentInstallStatus(context.Background(), id) }
			} else if in, ok := src.(client.NodeAPI); ok {
				install = func() (*client.AgentInstall, error) { return in.InstallAgentOn(context.Background(), dev, id) }
				status = func() (*client.AgentInstall, error) { return in.AgentInstallStatusOn(context.Background(), dev, id) }
			}
			r, err := install()
			if err != nil {
				fail(err)
				return
			}
			for r != nil && r.Running {
				p.App.Update(func() { nj.log = r.Log })
				time.Sleep(installPoll)
				if next, err := status(); err == nil && next != nil {
					r = next
				}
			}
			p.App.Update(func() {
				nj.running = false
				if r != nil {
					nj.ok, nj.log, nj.err = r.OK, r.Log, r.Error
				}
				if nj.ok {
					p.App.Refresh()
					if dev == "" && !update && !client.RoutesByModel(id) {
						openSetup(st, id) // set up on the Hub, where the pool is (Claude Code and Codex need none)
					}
				}
			})
		}()
	}
	switch {
	case j != nil && j.running:
		ui.Row(c).Gap(4).Tooltip(tail).Children(func() {
			ui.Spinner(c).Size(12, 12)
			ui.Text(c, nui.T("Installing…")).FontSize(nui.FSSm).TextColor(k.Text3)
		})
	case j != nil && (!j.ok || j.err != ""):
		tip := tail
		if tip == "" {
			tip = j.err
		}
		ui.Text(c, nui.T("Install failed")).FontSize(nui.FSSm).TextColor(k.Red).Tooltip(tip)
		if nui.Btn(c, nui.T("Retry"), "", nui.BtnDefault, nui.BtnSm).Disabled(disabled).Clicked() && !disabled {
			start()
		}
	default:
		label := nui.T("Install")
		if update {
			label = nui.T("Update")
		}
		if nui.Btn(c, label, "download", nui.BtnDefault, nui.BtnSm).Disabled(disabled).Tooltip(pr.Install).Clicked() && !disabled {
			start()
		}
	}
}

// ── Set up ──────────────────────────────────────────────────

// setupSheet is SetupSheet's state.
type setupSheet struct {
	id     string
	loaded bool
	cur    *client.AgentSetup
	mode   string // wayPool or wayDirect
	model  string
	busy   bool
	err    string
	done   *client.AgentSetup
	gen    int
}

func openSetup(st *state, id string) {
	st.setup = id
	st.sheet = setupSheet{id: id, mode: wayPool, gen: st.sheet.gen + 1}
}

// setupDialog sets an agent up one of the three ways the defaults offer
// (routeChoice): through the quota pool (a model of it; Paddock points the
// agent's own config at the gateway, backed up), on its vendor's own
// accounts only (Claude Code, Codex), or direct on its own sign-in.
func setupDialog(c *ui.Context, p *nui.Page, st *state, w *client.Workspace) {
	k := nui.Tok(c)
	s := &st.sheet
	open := st.setup != ""
	if !open {
		return
	}
	id := st.setup
	if !s.loaded && !s.busy && s.err == "" {
		s.busy = true
		gen := s.gen
		src := p.App.Backend().Source()
		load := func() {
			var v *client.AgentSetup
			var err error
			if ops, ok := src.(client.LocalAgents); ok {
				v, err = ops.AgentSetup(context.Background(), id)
			} else {
				err = client.ErrUnsupported
			}
			p.App.Update(func() {
				if s.gen != gen {
					return
				}
				s.busy, s.loaded = false, true
				if err != nil {
					s.err = nui.ErrText(err)
					return
				}
				s.cur = v
				if v != nil {
					if v.Mode != "" {
						s.mode = v.Mode
					}
					s.model = v.Model
				}
			})
		}
		go load()
	}
	name := id
	for _, pr := range w.Programs {
		if pr.ID == id {
			name = pr.Name
		}
	}
	vendor := nui.VendorName(id, name)
	launch := id == "claude" || id == "codex"
	apply := func() {
		s.busy, s.err = true, ""
		mode, model := s.mode, ""
		if mode == wayPool {
			model = s.model
		}
		src := p.App.Backend().Source()
		go func() {
			var v *client.AgentSetup
			var err error
			if ops, ok := src.(client.LocalAgents); ok {
				v, err = ops.SetUpAgent(context.Background(), id, mode, model)
			} else {
				err = client.ErrUnsupported
			}
			p.App.Update(func() {
				s.busy = false
				if err != nil {
					s.err = nui.ErrText(err)
					return
				}
				s.done = v
				delete(st.wiring, id) // read again
				p.App.Refresh()
			})
		}()
	}
	choice := func(m, title, body string) {
		bb := kit.CardButton(c.Key("b"+m)).Gap(4).Padding(12, 14).AlignItems(ui.Start).Label(title)
		on := s.mode == m
		bb.AccessSelected(on)
		if on {
			bb.BorderColor(k.Accent).InsetShadow(0, 0, 0, 1, k.Accent)
		}
		bb.Children(func() {
			ui.Text(c, title).FontWeight(600).TextColor(k.Text)
			ui.Text(c, body).FontSize(nui.FSSm).TextColor(k.Text3)
		})
		if bb.Clicked() {
			s.mode = m
		}
	}
	nui.SheetDialog(c, &open, nui.T("Set up {0}", name), 560, func() {
		ui.Column(c).Gap(8).Children(func() {
			switch {
			case !s.loaded && s.err == "":
				ui.Spinner(c).Size(16, 16)
			case s.done != nil:
				d := s.done
				title := nui.T("Own sign-in")
				if d.Mode == "pool" || client.RoutesByModel(id) {
					title = nui.T("Quota pool · {0}", d.Model)
				}
				ui.Text(c, title).FontWeight(600).TextColor(k.Text)
				if len(d.Changes) > 0 {
					ui.Text(c, nui.T("Changed, with a backup:")).FontSize(nui.FSSm).TextColor(k.Text3)
					for _, ch := range d.Changes {
						ui.Text(c.Key(ch), ch).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text2).Selectable()
					}
				} else if launch {
					ui.Text(c, nui.T("Set when Paddock starts it. Its own settings are untouched.")).FontSize(nui.FSSm).TextColor(k.Text3)
				} else {
					ui.Text(c, nui.T("Its own settings needed no change.")).FontSize(nui.FSSm).TextColor(k.Text3)
				}
			default:
				choice(wayPool, nui.T("Quota pool"), wayLine(wayPool, vendor)+" "+nui.T("Pick the model it starts with."))
				if s.mode == wayPool {
					ui.Row(c).PaddingLeft(4).Children(func() {
						nui.ModelPicker(c, &s.model, w.Models, "", 320)
					})
				}
				if !client.RoutesByModel(id) { // Claude Code and Codex: the pool only (0.0.23)
					choice(wayDirect, nui.T("Own sign-in"), wayLine(wayDirect, vendor))
				}
				if cur := s.cur; cur != nil && !launch {
					note := cur.Note
					if cur.Wireable {
						note = ""
						if s.mode == wayPool {
							note = nui.T("Paddock changes its settings to use the pool and keeps a backup")
						} else if cur.Wired {
							note = nui.T("Paddock puts its settings back as they were")
						}
					}
					if note != "" {
						nui.Faint(c, note)
					}
				}
			}
			if s.err != "" {
				nui.ErrorText(c, s.err)
			}
		})
	}, func() {
		if s.done != nil {
			if nui.Btn(c, nui.T("Done"), "", nui.BtnPrimary, nui.BtnMd).Clicked() {
				open = false
			}
			return
		}
		if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
			open = false
		}
		dis := s.busy || s.cur == nil || (s.mode == wayPool && s.model == "")
		label := nui.T("Apply")
		if s.busy && s.loaded {
			label = "…"
		}
		if nui.Btn(c, label, "", nui.BtnPrimary, nui.BtnMd).Disabled(dis).Clicked() && !dis {
			apply()
		}
	})
	if !open {
		st.setup = ""
		st.sheet = setupSheet{gen: s.gen + 1}
	}
}
