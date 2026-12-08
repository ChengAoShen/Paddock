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

// agentModes and agentEfforts are ui.tsx's: the modes and efforts an
// agent takes, English labels.
var agentModes = map[string][][2]string{
	"claude": {{"default", "Ask"}, {"acceptEdits", "Accept edits"}, {"plan", "Plan only"}, {"bypassPermissions", "Bypass"}},
	"codex":  {{"read-only", "Read only"}, {"auto", "Auto"}, {"full-access", "Full access"}},
}

var agentEfforts = map[string][]string{
	"claude":   {"low", "medium", "high"},
	"codex":    {"minimal", "low", "medium", "high"},
	"opencode": {"low", "medium", "high"},
}

type state struct {
	tab   string // "devices": the matrix of programs by machines
	asked string // the ?view= the tab was last set from
	open  string // the program whose defaults show
	setup string // the program being set up
	jobs  map[string]*job
	errs  map[string]string // DefaultsEditor's errors, by program
	sheet setupSheet
}

// installPoll is how often a running install is asked how it goes.
var installPoll = 1500 * time.Millisecond

// job is an install followed until it ends (InstallButton).
type job struct {
	running, ok bool
	log, err    string
}

func view(c *ui.Context, p *nui.Page) {
	root := ui.Column(c)
	st := ui.Local(root, "agents", func() state { return state{jobs: map[string]*job{}, errs: map[string]string{}} })
	w := p.Workspace()
	root.Children(func() {
		// Programs, or (when agents run on more than one machine) which
		// machine has which.
		var ms []client.Device
		if w != nil {
			ms = machines(w)
		}
		// /agents?view=devices opens on the matrix.
		if q := p.Query("view"); q != st.asked {
			st.asked, st.tab = q, ""
			if q == "devices" {
				st.tab = q
			}
		}
		tabs := func() {
			if len(ms) > 1 {
				nui.Seg(c, &st.tab, nui.Opts("", nui.T("Programs"), "devices", nui.T("Devices")))
			}
		}
		if p.Phone {
			nui.PhoneTitle(c, p, nui.T("Agent programs"))
			if len(ms) > 1 {
				ui.Row(c).Margin(0, 0, 10, 0).Children(tabs)
			}
		} else {
			nui.PageHead(c, nui.T("Agent programs"), nui.T("Coding agents on each device, how Paddock talks to them (ACP), and what each starts with. Every agent goes through the gateway unless set to direct."), tabs)
		}
		if w == nil {
			nui.Loading(c)
			return
		}
		if st.tab == "devices" && len(ms) > 1 {
			deviceMatrix(c, p, st, w, ms)
			setupDialog(c, p, st, w)
			return
		}
		if len(w.Programs) == 0 {
			nui.Empty(c, nui.T("No agent programs found"), func() {
				ui.Text(c, nui.T("agentd lists the agents it can start; install one with its command.")).TextAlign(ui.Center)
			})
			return
		}
		progs := slices.Clone(w.Programs)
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
		list := nui.CardList(c, func() {})
		narrow := p.Phone || (list.LayoutBounds().W > 0 && list.LayoutBounds().W <= 720)
		list.Children(func() {
			for _, pr := range progs {
				ui.Column(c.Key(pr.ID + "@" + pr.Device)).Children(func() {
					programRow(c, p, st, w, pr, narrow)
					if st.open == pr.ID {
						defaultsEditor(c, p, st, w, pr.ID)
					}
				})
			}
		})
		setupDialog(c, p, st, w)
	})
}

func programRow(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, pr client.Program, narrow bool) {
	k := nui.Tok(c)
	d := w.Defaults[pr.ID]
	full := can(w, "full")
	tracks := []ui.Track{ui.Fixed(20), ui.Fixed(200), ui.Fixed(180), ui.Fr(1).Min(0), ui.FitContent(), ui.FitContent()}
	if narrow {
		tracks = []ui.Track{ui.Fixed(20), ui.Fr(1).Min(0), ui.FitContent(), ui.FitContent()}
	}
	ui.Grid(c).ColumnTracks(tracks...).GapX(10).AlignItems(ui.Center).MinHeight(46).Padding(0, 12).Children(func() {
		nui.Logo(c, pr.Icon, pr.Name, 20)
		ui.Column(c).MinWidth(0).Children(func() {
			ui.Text(c, pr.Name).FontWeight(600).TextColor(k.Text).SingleLine()
			// The machine, only when agents run on more than one.
			if multiDevice(w) && pr.Device != "" {
				nui.Faint(c, pr.Device).SingleLine()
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
			// The defaults, cut at the end.
			ui.Row(c).Gap(4).MinWidth(0).Clip().Children(func() {
				if !pr.Installed {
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
					ui.Text(c, nui.T("agent's own model")).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text3).SingleLine().Shrink(0)
				}
				if d.Mode != "" {
					nui.Chip(c, "", nui.T(modeLabel(pr.ID, d.Mode)))
				}
				if d.Effort != "" {
					nui.Chip(c, "", nui.T("effort {0}", nui.T(d.Effort)))
				}
			})
		}
		// The wiring.
		ui.Row(c).Children(func() {
			switch {
			case narrow || !pr.Installed:
			case pr.Wiring == "direct" || d.Direct:
				ui.Text(c, nui.T("Direct to vendor")).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine()
			default:
				nui.Chip(c, "", nui.T("Through gateway"))
			}
		})
		// The actions.
		ui.Row(c).Gap(4).Justify(ui.End).Children(func() {
			if pr.Installed {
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
			} else if pr.Install != "" {
				installButton(c, p, st, pr, "", !full)
			}
		})
	})
}

func modelIcon(w *client.Workspace, id string) string {
	for _, m := range w.Models {
		if m.ID == id {
			return m.Icon
		}
	}
	return ""
}

func modeLabel(agent, mode string) string {
	for _, m := range agentModes[agent] {
		if m[0] == mode {
			return m[1]
		}
	}
	return mode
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
// a node's Device.ID (the Devices view), installed through the Hub.
func installButton(c *ui.Context, p *nui.Page, st *state, pr client.Program, dev string, disabled bool) {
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
			if in, ok := src.(client.Installer); ok && dev == "" {
				install = func() (*client.AgentInstall, error) { return in.InstallAgent(context.Background(), id) }
				status = func() (*client.AgentInstall, error) { return in.AgentInstallStatus(context.Background(), id) }
			} else if in, ok := src.(client.MachineInstaller); ok {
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
					if dev == "" {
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
		if nui.Btn(c, nui.T("Install"), "download", nui.BtnDefault, nui.BtnSm).Disabled(disabled).Tooltip(pr.Install).Clicked() && !disabled {
			start()
		}
	}
}

// defaultsEditor sets what a new session of the agent starts with.
func defaultsEditor(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, id string) {
	k := nui.Tok(c)
	cur := w.Defaults[id]
	save := func(change func(d *client.AgentDefault)) {
		d := cur
		change(&d)
		delete(st.errs, id)
		p.App.Do(func(ctx context.Context, s client.Source) error {
			ops, ok := s.(client.DefaultsOps)
			if !ok {
				return client.ErrUnsupported
			}
			err := ops.SetDefault(ctx, id, d)
			if err != nil {
				p.App.Update(func() { st.errs[id] = nui.ErrText(err) })
			}
			return err
		}, nil)
	}
	field := func(label string, build func()) {
		ui.Column(c.Key(label)).Gap(4).Children(func() {
			nui.SectLabel(c, label)
			build()
		})
	}
	ui.Row(c).Wrap().Gap(16).AlignItems(ui.End).Padding(4, 12, 14, 44).Children(func() {
		field(nui.T("Default model"), func() {
			v := cur.Model
			if nui.ModelPicker(c, &v, w.Models, "", 240).Changed() {
				save(func(d *client.AgentDefault) { d.Model = v })
			}
		})
		if modes := agentModes[id]; modes != nil {
			field(nui.T("Mode"), func() {
				opts := []nui.Option{{Value: "", Label: nui.T("Agent's default")}}
				for _, m := range modes {
					opts = append(opts, nui.Option{Value: m[0], Label: nui.T(m[1])})
				}
				v := cur.Mode
				if nui.Dropdown(c, &v, opts, nui.DropdownOpts{Placeholder: v}).Changed() {
					save(func(d *client.AgentDefault) { d.Mode = v })
				}
			})
		}
		if efforts := agentEfforts[id]; efforts != nil {
			field(nui.T("Reasoning effort"), func() {
				opts := []nui.Option{{Value: "", Label: nui.T("Default")}}
				for _, e := range efforts {
					opts = append(opts, nui.Option{Value: e, Label: nui.T(e)})
				}
				v := cur.Effort
				if nui.Dropdown(c, &v, opts, nui.DropdownOpts{Placeholder: v}).Changed() {
					save(func(d *client.AgentDefault) { d.Effort = v })
				}
			})
		}
		field(nui.T("Device"), func() {
			opts := []nui.Option{{Value: "", Label: nui.T("The Hub")}}
			for _, d := range w.Devices {
				if d.Perm == "" && d.Kind != "phone" {
					opts = append(opts, nui.Option{Value: d.Name, Label: d.Name})
				}
			}
			v := cur.Device
			if nui.Dropdown(c, &v, opts, nui.DropdownOpts{Placeholder: v}).Changed() {
				save(func(d *client.AgentDefault) { d.Device = v })
			}
		})
		native := false
		for _, pr := range w.Programs {
			if pr.ID == id && pr.Native {
				native = true
			}
		}
		if native {
			field(nui.T("Connection"), func() {
				v := cur.Driver
				opts := []nui.Option{{Value: "", Label: nui.T("ACP adapter")}, {Value: "native", Label: nui.T("Native protocol")}}
				if nui.Dropdown(c, &v, opts, nui.DropdownOpts{}).Changed() {
					save(func(d *client.AgentDefault) { d.Driver = v })
				}
			})
		}
		label := nui.T("Direct to its own subscription")
		if id == "claude" {
			label = nui.T("Direct to Anthropic")
		}
		field(label, func() {
			ui.Row(c).Height(30).Gap(8).Children(func() {
				on := cur.Direct
				if nui.Toggle(c, &on).Label(label).Changed() {
					save(func(d *client.AgentDefault) { d.Direct = on })
				}
				nui.Faint(c, nui.T("Skips the gateway: no routing, no quota pooling"))
			})
		})
		if e := st.errs[id]; e != "" {
			nui.ErrorText(c, e)
		}
		_ = k
	})
}

// ── Set up ──────────────────────────────────────────────────

// setupSheet is SetupSheet's state.
type setupSheet struct {
	id     string
	loaded bool
	cur    *client.AgentSetup
	mode   string
	model  string
	sw     bool // direct: switch between its own accounts
	busy   bool
	err    string
	done   *client.AgentSetup
	gen    int
}

func openSetup(st *state, id string) {
	st.setup = id
	st.sheet = setupSheet{id: id, mode: "pool", gen: st.sheet.gen + 1}
}

// setupDialog sets an agent up: through the quota pool (a model of it;
// Paddock points the agent's own config at the gateway, backed up) or
// direct to its own subscription.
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
			if ops, ok := src.(client.SetupOps); ok {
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
					s.sw = v.Switch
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
	launch := id == "claude" || id == "codex"
	apply := func() {
		s.busy, s.err = true, ""
		mode, model, sw := s.mode, "", s.sw
		if mode == "pool" {
			model = s.model
		}
		switchable := s.cur != nil && s.cur.Switchable
		src := p.App.Backend().Source()
		go func() {
			var v *client.AgentSetup
			var err error
			swo, hasSwitch := src.(client.SwitchOps)
			if ops, ok := src.(client.SetupOps); ok && mode == "direct" && switchable && hasSwitch {
				v, err = swo.SetUpDirect(context.Background(), id, sw)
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
		bb := ui.ButtonBase(c.Key("b" + m)).Justify(ui.Start).AlignItems(ui.Start)
		on := s.mode == m
		bb.Column().Gap(4).Padding(12, 14).Radius(nui.RCard).Background(k.FrostBG).Border(1, k.FrostBorder).Label(title).AccessSelected(on)
		if on {
			bb.BorderColor(k.Accent).InsetShadow(0, 0, 0, 1, k.Accent)
		} else if bb.Hovered() {
			bb.Background(k.Hover.Over(k.FrostBG))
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
				title := nui.T("Direct to its own subscription")
				if d.Switch {
					title = nui.T("Its own subscription, switching accounts when one runs out")
				}
				if d.Mode == "pool" {
					title = nui.T("Through the quota pool · {0}", d.Model)
				}
				ui.Text(c, title).FontWeight(600).TextColor(k.Text)
				if len(d.Changes) > 0 {
					ui.Text(c, nui.T("Changed, with a backup Paddock can restore:")).FontSize(nui.FSSm).TextColor(k.Text3)
					for _, ch := range d.Changes {
						ui.Text(c.Key(ch), ch).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text2).Selectable()
					}
				} else if launch {
					ui.Text(c, nui.T("Paddock gives it the gateway when it starts it: its own config is untouched.")).FontSize(nui.FSSm).TextColor(k.Text3)
				} else {
					ui.Text(c, nui.T("Its own config needed no change.")).FontSize(nui.FSSm).TextColor(k.Text3)
				}
			default:
				choice("pool", nui.T("Through the quota pool"), nui.T("Every plan in the pool, switching accounts when one runs out. Pick the model it starts with."))
				if s.mode == "pool" {
					ui.Row(c).PaddingLeft(4).Children(func() {
						nui.ModelPicker(c, &s.model, w.Models, "", 320)
					})
				}
				choice("direct", nui.T("Direct to its own subscription"), nui.T("Its own sign-in, as if Paddock weren't there: no routing, no pooling."))
				if s.mode == "direct" && s.cur != nil && s.cur.Switchable {
					ui.Column(c).Gap(2).PaddingLeft(4).Children(func() {
						nui.CheckBox(c, &s.sw, nui.T("When an account runs out, switch to my next {0} account", name))
						nui.Faint(c, nui.T("Stays on {0}'s own models. Add more accounts under Subscriptions.", name))
					})
				}
				if cur := s.cur; cur != nil && !launch {
					note := cur.Note
					if cur.Wireable {
						note = ""
						if s.mode == "pool" {
							note = nui.T("Paddock points its own config at the gateway and keeps a backup.")
						} else if cur.Wired {
							note = nui.T("Paddock puts its own config back as it was.")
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
		dis := s.busy || s.cur == nil || (s.mode == "pool" && s.model == "")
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

// multiDevice: the workspace's programs are on more than one machine.
func multiDevice(w *client.Workspace) bool {
	for _, pr := range w.Programs {
		if pr.Device != w.Programs[0].Device {
			return true
		}
	}
	return false
}
