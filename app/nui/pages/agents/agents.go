// Package agents is the native Agent programs page (frontend/src/pages/
// resources.tsx, Agents): the coding agents on each device, how Paddock
// talks to them, what each starts with, installing one and setting it up
// through the quota pool or direct to its own subscription.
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
	"droid", "kiro", "hermes", "openclaw", "pi", "qoder", "codebuddy", "auggie", "vibe", "crush", "dsh", "mcode", "codewhale"}

func rank(id string) int {
	if i := slices.Index(fame, id); i >= 0 {
		return i
	}
	return len(fame)
}

type state struct {
	open   string // the program whose defaults show
	setup  string // the program being set up
	jobs   map[string]*job
	errs   map[string]string // DefaultsEditor's errors, by program
	drafts map[string]*draft // the working settings being edited, by program
	groups map[string]bool   // the editor's folds, as left (kept between launches)
	sheet  setupSheet
}

// installPoll is how often a running install is asked how it goes.
const installPoll = 1500 * time.Millisecond

// job is an install followed until it ends (InstallButton).
type job struct {
	running, ok bool
	log, err    string
}

func view(c *ui.Context, p *nui.Page) {
	root := ui.Column(c)
	st := ui.Local(root, "agents", func() state {
		return state{jobs: map[string]*job{}, errs: map[string]string{}, drafts: map[string]*draft{}}
	})
	w := p.Workspace()
	root.Children(func() {
		// The programs of one machine, chosen at the top right.
		var ms []client.Device
		if w != nil {
			ms = machines(w)
		}
		cur, haveMachine := shownMachine(p.App, ms)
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
		// Without a list of machines these are the Hub's.
		here := onHub(cur) || !haveMachine
		progs := w.Programs
		if haveMachine {
			progs = programsOn(w, cur)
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
		progs = slices.Clone(progs)
		// Installed first, then the rest; each in the usual order.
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
		list := kit.Card(c).Padding(0).Gap(0).Dividers(1, nui.Tok(c).Hairline)
		lw := nui.Room(list, "programs", 0)
		narrow := p.Phone || (lw > 0 && lw <= 720)
		list.Children(func() {
			for _, pr := range progs {
				ui.Column(c.Key(pr.ID + "@" + pr.Device)).Children(func() {
					programRow(c, p, st, w, pr, narrow, onMachine{ms: ms, cur: cur, here: here})
					if here && st.open == pr.ID {
						defaultsEditor(c, p, st, w, pr)
					}
				})
			}
		})
		setupDialog(c, p, st, w)
	})
}

// onMachine is the machine a row is shown for: the machines, the one
// shown, and whether it is the Hub (whose rows have defaults and setup).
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

// actionsW is the width of a row's buttons at their most: Update, Set up
// and Defaults (wider in English than in Chinese).
func actionsW() float32 {
	if nui.Lang() == "zh" {
		return 190
	}
	return 230
}

func programRow(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, pr client.Program, narrow bool, m onMachine) {
	k := nui.Tok(c)
	d := w.Defaults[pr.ID]
	full := can(w, "full")
	// Each row is a grid of its own: the actions keep one width in every
	// row (Update, Set up, Defaults), so the Quota pool chips and the
	// buttons stand in one column whether a row has Update or not.
	tracks := []ui.Track{ui.Fixed(20), ui.Fixed(200), ui.Fixed(180), ui.Fr(1).Min(0), ui.FitContent(), ui.Fixed(actionsW())}
	if narrow {
		tracks = []ui.Track{ui.Fixed(20), ui.Fr(1).Min(0), ui.FitContent(), ui.FitContent()}
	}
	// Room above and below a row of three lines (a program also on
	// other machines): its name and last line touched the hairlines.
	padY := float32(6)
	if p.Phone {
		padY = 0
	}
	ui.Grid(c).ColumnTracks(tracks...).GapX(10).AlignItems(ui.Center).MinHeight(46).Padding(padY, 12).Children(func() {
		nui.Logo(c, pr.Icon, pr.Name, 20)
		ui.Column(c).MinWidth(0).Children(func() {
			name := ui.Text(c, pr.Name).FontWeight(600).TextColor(k.Text).SingleLine()
			// What it does under Paddock, found by running it: what it
			// misses under its name, the rest in the tooltip.
			if l, tip := limitLine(pr); pr.Installed && (l != "" || tip != "") {
				if l != "" {
					nui.Faint(c, l).SingleLine().Tooltip(tip)
				} else {
					name.Tooltip(tip)
				}
			}
			// The other machines that have it: one click shows them.
			if others := alsoOn(m.ms, m.cur, pr.ID); len(others) > 0 {
				ui.Row(c.Key("also")).Gap(2).AlignItems(ui.Center).MinWidth(0).Clip().Children(func() {
					nui.Faint(c, nui.T("Also on:")).SingleLine().Shrink(0)
					for _, o := range others {
						if nui.Btn(c.Key(o.ID), o.Name, "", nui.BtnGhost, nui.BtnXs).Clicked() {
							machineChoiceOf(p.App).id = o.ID
						}
					}
				})
			}
		})
		if !narrow {
			// The version.
			ui.Row(c).Gap(4).MinWidth(0).Children(func() {
				if !pr.Installed {
					ui.Text(c, nui.T("Not installed")).FontSize(nui.FSSm).TextColor(k.Text3).SingleLine()
					return
				}
				v := pr.Version
				if v == "" {
					v = "—"
				}
				ui.Text(c, v).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text).SingleLine()
				if pr.Latest != "" && pr.Version != "" && pr.Latest != pr.Version {
					nui.GoldChip(c, nui.T("{0} available", pr.Latest))
				}
			})
			// The defaults: the chips go under the model where the column
			// is narrow (cut, they showed half a character: "推").
			ui.Row(c).Gap(4).MinWidth(0).Wrap().AlignItems(ui.Center).Clip().Children(func() {
				if !pr.Installed || !m.here {
					return
				}
				if d.Model != "" {
					if strings.HasPrefix(d.Model, "group/") {
						nui.Icon(c, "arrow.triangle.branch", 13).TextColor(k.Text2)
					} else {
						nui.Logo(c, modelIcon(w, d.Model), "", 13)
					}
					ui.Text(c, d.Model).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().Shrink(0)
				} else {
					ui.Text(c, nui.T("agent's own model")).FontSize(nui.FSSm).TextColor(k.Text3).SingleLine().Shrink(0)
				}
				if d.Mode != "" {
					nui.Chip(c, "", nui.AgentChoice(d.Mode, modeLabel(pr, d.Driver, d.Mode)))
				}
				if d.Effort != "" {
					nui.Chip(c, "", nui.T("effort {0}", nui.AgentChoice(d.Effort, effortLabel(d.Effort))))
				}
			})
		}
		// The wiring.
		ui.Row(c).Children(func() {
			switch {
			case narrow || !pr.Installed || !m.here:
			case d.Direct && d.Switch && switchable[pr.ID]:
				ui.Text(c, nui.T("{0} accounts only", nui.VendorName(pr.ID, pr.Name))).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine()
			case pr.Wiring == "direct" || d.Direct:
				ui.Text(c, nui.T("Direct to vendor")).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine()
			default:
				nui.Chip(c, "", nui.T("Quota pool"))
			}
		})
		// The actions.
		ui.Row(c).Gap(4).Justify(ui.End).MinWidth(0).Children(func() {
			// A newer version than this machine has, and an installer.
			update := pr.Installed && pr.Latest != "" && pr.Version != "" && pr.Latest != pr.Version && pr.Install != ""
			if (!pr.Installed || update) && pr.Install != "" {
				installButton(c, p, st, pr, m.dev(), update, !full)
			}
			if pr.Installed && m.here && p.Phone {
				// A phone: Set up and Defaults behind one ⋯ of a finger's
				// size, leaving the name its room (two small buttons cut
				// it to "Claude Co…" at 360 wide).
				phoneActions(c, st, pr, full)
				return
			}
			if pr.Installed && m.here {
				if nui.Btn(c, nui.T("Set up"), "", nui.BtnDefault, nui.BtnSm).Disabled(!full).Clicked() && full {
					openSetup(st, pr.ID)
				}
				label := nui.T("Defaults")
				if st.open == pr.ID {
					label = nui.T("Done")
				}
				if nui.Btn(c, label, "", nui.BtnDefault, nui.BtnSm).Disabled(!full).Clicked() && full {
					if st.open == pr.ID {
						st.open = ""
					} else {
						st.open = pr.ID
					}
				}
			}
		})
	})
}

// phoneActions is a phone row's ⋯: Set up, and Defaults (or Done while
// they are open).
func phoneActions(c *ui.Context, st *state, pr client.Program, full bool) {
	if st.open == pr.ID {
		if nui.Btn(c, nui.T("Done"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
			st.open = ""
		}
		return
	}
	b := nui.IconBtn(c.Key("more"), "more", nui.T("More")+": "+pr.Name, 16).Size(44, 44).Margin(-6, -8, -6, 0)
	if !full {
		// Set up and Defaults need the full app (the desktop buttons are
		// Disabled): a dimmed ⋯ rather than one that does nothing.
		b.Disabled(true)
		return
	}
	b.PopoverMenuButton(func(m *ui.Menu) {
		if nui.MenuLine(m.Item(nui.T("Set up")).ID("setup"), "settings", nui.T("Set up"), "").Chosen() {
			openSetup(st, pr.ID)
		}
		if nui.MenuLine(m.Item(nui.T("Defaults")).ID("defaults"), "wrench", nui.T("Defaults"), "").Chosen() {
			st.open = pr.ID
		}
	}, nui.MenuLook(c, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd}))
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

func modelIcon(w *client.Workspace, id string) string {
	for _, m := range w.Models {
		if m.ID == id {
			return m.Icon
		}
	}
	return ""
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
					if dev == "" && !update {
						openSetup(st, id) // set up on the Hub, where the pool is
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

// defaultsEditor sets what a new session of the agent starts with: its
// model, mode and effort (from the lists the agent last reported), where
// it runs, and its working settings (settingsEditor).
func defaultsEditor(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, pr client.Program) {
	id := pr.ID
	cur := w.Defaults[id]
	saveThen := func(change func(d *client.AgentDefault), done func()) {
		d := cur
		change(&d)
		delete(st.errs, id)
		p.App.Do(func(ctx context.Context, s client.Source) error {
			ops, ok := s.(client.SettingsAPI)
			if !ok {
				return client.ErrUnsupported
			}
			err := ops.SetDefault(ctx, id, d)
			if err != nil {
				p.App.Update(func() { st.errs[id] = nui.ErrText(err) })
			}
			return err
		}, done)
	}
	save := func(change func(d *client.AgentDefault)) { saveThen(change, nil) }
	field := func(label string, build func()) { editorField(c, p, label, "", build) }
	// Mode and effort are the program's own: said when only its
	// documentation vouches for them.
	tagged := func(label string, build func()) {
		note := ""
		if pr.Tunable.Unverified {
			note = pr.Name
		}
		editorField(c, p, label, note, build)
	}
	top := func() {
		if pr.UserDefaultMode == "bypassPermissions" && cur.Mode == "" {
			// Not inherited: offered once; either answer is kept as the
			// default mode, which hides this.
			k := nui.Tok(c)
			ui.Row(c).Gap(8).Wrap().Children(func() {
				ui.Text(c, nui.T("Your Claude Code defaults to bypass. Paddock asks before changes.")).FontSize(nui.FSSm).TextColor(k.Text2)
				if nui.Btn(c, nui.T("Use bypass here too"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
					save(func(d *client.AgentDefault) { d.Mode = "bypassPermissions" })
				}
				if nui.Btn(c, nui.T("Dismiss"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
					save(func(d *client.AgentDefault) { d.Mode = "default" })
				}
			})
		}
		editorRow(c, p, "defaults", 4, func() {
			field(nui.T("Default model"), func() {
				v := cur.Model
				if fit(p, nui.ModelPicker(c, &v, defaultModels(w, pr.ID, cur), "", 240)).Changed() {
					save(func(d *client.AgentDefault) { d.Model = v })
				}
			})
			if modes := modesOf(pr, cur.Driver); len(modes) > 0 {
				tagged(nui.T("Mode"), func() {
					opts := []nui.Option{{Value: "", Label: nui.T("Agent's default")}}
					for _, m := range modes {
						opts = append(opts, nui.Option{Value: m[0], Label: nui.AgentChoice(m[0], m[1])})
					}
					v := cur.Mode
					if fit(p, nui.Dropdown(c, &v, opts, nui.DropdownOpts{Placeholder: v, Field: p.Phone})).Changed() {
						save(func(d *client.AgentDefault) { d.Mode = v })
					}
				})
			}
			if efforts := effortsOf(pr); len(efforts) > 0 {
				tagged(nui.T("Reasoning effort"), func() {
					opts := []nui.Option{{Value: "", Label: nui.T("Default")}}
					for _, e := range efforts {
						opts = append(opts, nui.Option{Value: e[0], Label: nui.AgentChoice(e[0], e[1])})
					}
					v := cur.Effort
					if fit(p, nui.Dropdown(c, &v, opts, nui.DropdownOpts{Placeholder: v, Field: p.Phone})).Changed() {
						save(func(d *client.AgentDefault) { d.Effort = v })
					}
				})
			}
			field(nui.T("Machine"), func() {
				opts := []nui.Option{{Value: "", Label: nui.T("The Hub")}}
				for _, d := range w.Devices {
					if d.Perm == "" && d.Kind != "phone" {
						opts = append(opts, nui.MachineOption(w, d.Name))
					}
				}
				v := cur.Device
				if fit(p, nui.Dropdown(c, &v, opts, nui.DropdownOpts{Placeholder: v, Field: p.Phone})).Changed() {
					save(func(d *client.AgentDefault) { d.Device = v })
				}
			})
			if pr.Native {
				field(nui.T("Connection"), func() {
					v := cur.Driver
					opts := []nui.Option{{Value: "", Label: nui.T("ACP adapter")}, {Value: "native", Label: nui.T("Native protocol")}}
					if fit(p, nui.Dropdown(c, &v, opts, nui.DropdownOpts{Field: p.Phone})).Changed() {
						save(func(d *client.AgentDefault) { d.Driver = v })
					}
				})
			}
			field(nui.T("Models through"), func() { routeChoice(c, p, w, id, cur, save) })
			if e := st.errs[id]; e != "" {
				nui.ErrorText(c, e)
			}
		})
	}
	settingsEditor(c, p, st, pr, cur, top, saveThen)
}

// ── Set up ──────────────────────────────────────────────────

// setupSheet is SetupSheet's state.
type setupSheet struct {
	id     string
	loaded bool
	cur    *client.AgentSetup
	mode   string // wayPool, wayOnly (direct, switching its own accounts) or wayDirect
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
					if s.mode == wayDirect && v.Switch && v.Switchable {
						s.mode = wayOnly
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
		mode, model, sw := s.mode, "", s.mode == wayOnly
		switch mode {
		case wayPool:
			model = s.model
		case wayOnly:
			mode = wayDirect // direct, switching between its own accounts
		}
		switchable := s.cur != nil && s.cur.Switchable
		src := p.App.Backend().Source()
		go func() {
			var v *client.AgentSetup
			var err error
			if ops, ok := src.(client.LocalAgents); ok && mode == "direct" && switchable {
				v, err = ops.SetUpDirect(context.Background(), id, sw)
			} else if ok {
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
				title := nui.T("Direct sign-in")
				if d.Switch {
					title = nui.T("{0} accounts only", vendor)
				}
				if d.Mode == "pool" {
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
				if s.cur != nil && s.cur.Switchable {
					choice(wayOnly, nui.T("{0} accounts only", vendor), wayLine(wayOnly, vendor)+" "+nui.T("Add more accounts under Subscriptions."))
				}
				choice(wayDirect, nui.T("Direct sign-in"), wayLine(wayDirect, vendor))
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
