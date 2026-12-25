package settings

import (
	"context"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// secretaryProgram is the program the Bot runs: the chosen one, else the
// one the Hub named (its default) by its display name.
func secretaryProgram(w *client.Workspace, agent, name string) string {
	if agent != "" || w == nil {
		return agent
	}
	for _, pr := range w.Programs {
		if name != "" && pr.Name == name {
			return pr.ID
		}
	}
	return ""
}

// secretaryModels is what the new-conversation picker offers for the
// chosen program (client.OwnModels), then the pool's groups as an option.
func secretaryModels(w *client.Workspace, agent, name string) []client.ModelInfo {
	out := client.OwnModels(w, secretaryProgram(w, agent, name))
	if w != nil {
		for _, m := range w.Models {
			if m.Group {
				out = append(out, m)
			}
		}
	}
	return out
}

// bot is the category while it shows: the Secretary as the Hub has it, and
// its settings, what was just set showing while its save runs.
type bot struct {
	p  *page
	at *ui.Memo[client.Secretary]
}

func (b *bot) get() client.SecretarySettings {
	return nui.Chosen(b.p.App, "settings:secretary", b.at.Get().SecretarySettings)
}

func (b *bot) save(change func(*client.SecretarySettings)) {
	next := b.get()
	change(&next)
	next.Lang = nui.Lang() // it answers in the app's language
	b.p.App.DoErr(func(ctx context.Context, src client.Source) error {
		api, ok := src.(client.WorkspaceAPI)
		if !ok {
			return client.ErrUnsupported
		}
		_, err := api.SaveSecretary(ctx, next)
		return err
	}, nui.Choose(b.p.App, "settings:secretary", b.at.Get().SecretarySettings, next))
}

func (b *bot) now() *client.Secretary { v := b.at.Get(); return &v }

func (b *bot) on() bool { return b.get().Enabled }

// program is the agent program it runs.
func (b *bot) program() string {
	return secretaryProgram(b.p.Workspace(), b.get().Agent, b.at.Get().AgentName)
}

// toggle is a switch of one of its settings.
func (b *bot) toggle(label string, part func(x *client.SecretarySettings) *bool) ui.Element {
	return nui.Toggle(func() bool { x := b.get(); return *part(&x) }, func(on bool) {
		b.save(func(x *client.SecretarySettings) { *part(x) = on })
	}).Label(label)
}

var smallDrop = nui.DropdownOpts{Small: true}

// secretary is Settings › Secretary Bot: on or off (off by default: nothing
// runs and no quota is used until it is on), its agent program and model,
// what it may do, the briefings, a fresh conversation and its notes.
func (p *page) secretary() {
	b := &bot{p: p, at: nui.PickList(p.Page, func(w *client.Workspace) client.Secretary {
		if w.Secretary == nil {
			return client.Secretary{}
		}
		return *w.Secretary
	})}
	group("", func() {
		nui.SettingRow(nui.T("Turn it on"), nui.T("Watches every team and tells you what needs you. Off, it uses no quota."), func() {
			label := nui.T("Turn Secretary Bot on")
			// No account in the pool (a subscription or an API key): the Hub
			// refuses to turn it on (SPEC-界面 §8), so the switch is grey and
			// the way to one is beside it.
			ui.Show(func() bool { return !b.on() && b.now().NeedsSubscription() }, func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					nui.Faint(nui.T("Add a subscription or an API key to turn it on"))
					nui.Btn(nui.T("Add an account"), "", nui.BtnDefault, nui.BtnSm).OnClick(func() { p.Go("/quotas") })
					nui.Toggle(b.on, func(bool) {}).Label(label).Disabled(true).Style(s.Opacity(.45))
				})
			}, func() { b.toggle(label, func(x *client.SecretarySettings) *bool { return &x.Enabled }) })
		})
		ui.Show(func() bool { return b.now().KeyOnly() }, b.cost)
		ui.Show(b.on, b.rows)
	})
	ui.Show(b.on, func() {
		b.grants()
		ui.Show(func() bool { return b.at.Get().NotesPreview != "" }, func() {
			// What it keeps in NOTES.md, its memory.
			nui.Frost(ui.Column().Style(s.Padding(10, 14), s.Radius(nui.RCard), s.Gap(4), s.Margin(8, 0, 0, 0))).Label(nui.T("Its notes")).Children(func() {
				nui.Faint(nui.T("Its notes") + " · NOTES.md")
				ui.Text(func() string { return b.at.Get().NotesPreview }).Style(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text2), s.MaxLines(8))
			})
		})
	})
}

// rows are its settings while it is on.
func (b *bot) rows() {
	p := b.p
	tipRow(nui.T("Agent program"), nui.T("Changing it starts a new conversation. Notes stay."), func() {
		nui.Dropdown(func() string { return b.get().Agent }, nui.PickList(p.Page, func(w *client.Workspace) []nui.Option {
			var out []nui.Option
			for _, pr := range w.Programs {
				if pr.Installed {
					out = append(out, nui.Option{Value: pr.ID, Label: pr.Name, Logo: pr.Icon})
				}
			}
			return out
		}), nui.DropdownOpts{Small: true, Placeholder: ui.Untrack(b.at.Get).AgentName}, func(v string) {
			b.save(func(x *client.SecretarySettings) { x.Agent, x.Model, x.Effort = v, "", "" })
		})
	})
	tipRow(nui.T("Model"), nui.T("A mid-tier model is plenty"), func() {
		nui.ModelPicker(func() string { return b.get().Model }, nui.PickList(p.Page, func(w *client.Workspace) []client.ModelInfo {
			return secretaryModels(w, b.get().Agent, b.at.Get().AgentName)
		}), "", 220, func(v string) { b.save(func(x *client.SecretarySettings) { x.Model = v }) })
	})
	ui.Show(func() bool { return len(nui.EffortsOf(b.program())) > 0 }, func() {
		tipRow(nui.T("Reasoning effort"), nui.T("Lower is quicker and spends less"), func() {
			nui.Dropdown(func() string { return b.get().Effort }, func() []nui.Option {
				opts := []nui.Option{{Value: "", Label: nui.T("Agent's own default")}}
				for _, e := range nui.EffortsOf(b.program()) {
					opts = append(opts, nui.Option{Value: e, Label: nui.T(e)})
				}
				return opts
			}, smallDrop, func(v string) { b.save(func(x *client.SecretarySettings) { x.Effort = v }) })
		})
	})
	nui.SettingRow(nui.T("What it may do"), nui.T("Dangerous operations, modes and rules always stay yours"), func() {
		nui.Dropdown(func() string {
			if b.get().Act == client.SecretaryAnswer {
				return client.SecretaryAnswer
			}
			return client.SecretaryAdvise
		}, []nui.Option{{Value: client.SecretaryAdvise, Label: nui.T("Advise only")},
			{Value: client.SecretaryAnswer, Label: nui.T("Answer routine approvals and questions")}}, smallDrop,
			func(v string) { b.save(func(x *client.SecretarySettings) { x.Act = v }) })
	})
	nui.SettingRow(nui.T("Stop and resume agents"), "", func() {
		b.toggle(nui.T("Let it stop and resume agents"), func(x *client.SecretarySettings) *bool { return &x.Control })
	})
	tipRow(nui.T("Brief me"), nui.T("Approvals, messages and failures reach it, and it tells you what matters"), func() {
		b.toggle(nui.T("Turn briefings on"), func(x *client.SecretarySettings) *bool { return &x.Brief })
	})
	ui.Show(func() bool { return b.get().Brief }, func() {
		nui.SettingRow(nui.T("Briefings an hour, at most"), func() string { return nui.T("{0} this hour", b.at.Get().Briefs) }, func() {
			at := func() int { return max(b.get().HourlyCap, 1) }
			smallNumbers(at, []int{5, 10, 20, 40}, strconv.Itoa, func(n int) { b.save(func(x *client.SecretarySettings) { x.HourlyCap = n }) })
		})
	})
	tipRow(nui.T("Its conversation"), nui.T("It answers in the app's language and remembers your preferences"), func() {
		c := ui.Current()
		ui.Row().Style(s.Gap(8)).Children(func() {
			notes := func() string { return b.at.Get().Notes }
			ui.Show(func() bool { return notes() != "" && nui.FilesHere(p.App, p.Workspace(), "") }, func() {
				nui.Btn(nui.T("Open notes"), "", nui.BtnDefault, nui.BtnSm).Tooltip(notes).OnClick(func() { c.OpenURL("file://" + notes()) })
			})
			ui.Show(func() bool { return b.at.Get().Session != "" }, func() {
				nui.Btn(nui.T("Reset conversation"), "", nui.BtnDefault, nui.BtnSm).Tooltip(nui.T("A fresh conversation, notes kept")).OnClick(func() {
					p.App.Do(func(ctx context.Context, src client.Source) error {
						api, ok := src.(client.WorkspaceAPI)
						if !ok {
							return client.ErrUnsupported
						}
						_, err := api.ResetSecretary(ctx)
						return err
					}, nil)
				})
			})
		})
	})
}

// smallNumbers is a small dropdown of numbers in words, the one kept among
// them whatever it is.
func smallNumbers(at func() int, choices []int, label func(int) string, set func(int)) {
	numbersIn(smallDrop, at, at, choices, label, set)
}

// cost is what the Bot costs where only API keys pay for it (billed per
// token): a rough day's cost on its model, and a cheaper model of its
// program, one press away. Shown before it is turned on, and after.
func (b *bot) cost() {
	model := func() string {
		m := b.get().Model
		if m == "" {
			m = b.at.Get().Model
		}
		if m == "" {
			for _, pr := range b.p.Workspace().Programs {
				if pr.ID == b.program() {
					m = pr.Model
				}
			}
		}
		return m
	}
	cheaper := func() (string, float64) { return client.CheaperSecretaryModel(b.p.Workspace(), b.program(), model()) }
	nui.SettingRow(nui.T("What it costs"), func() string {
		if usd, ok := client.SecretaryDayCost(model()); ok {
			return nui.T("Only API keys pay for it here: it is billed per token, roughly {0} a day when busy on {1}.", nui.Money(usd), nui.ProgramModelName(model()))
		}
		return nui.T("Only API keys pay for it here: it is billed per token.")
	}, func() {
		ui.Show(func() bool { m, _ := cheaper(); return m != "" }, func() {
			nui.Btn(func() string {
				m, usd := cheaper()
				return nui.T("Use {0} (about {1} a day)", nui.ProgramModelName(m), nui.Money(usd))
			}, "", nui.BtnDefault, nui.BtnSm).OnClick(func() {
				m, _ := cheaper()
				b.save(func(x *client.SecretarySettings) { x.Model = m })
			})
		})
	})
}

// grantLabel is a standing grant's kind in words: its row's title and
// what it covers.
func grantLabel(kind string) (string, string) {
	switch kind {
	case "start":
		return nui.T("Start agents"), nui.T("Start a team, or give an agent that is there a task")
	case "goal":
		return nui.T("Set agents' goals"), nui.T("Set or clear an agent's own goal")
	case "retry":
		return nui.T("Retry agents"), nui.T("Have an agent that stopped try again")
	case "review":
		return nui.T("Ask for reviews"), nui.T("Have an agent's changes reviewed")
	}
	return nui.T("Merge work"), nui.T("Merge agents' branches into one")
}

// grants are the standing grants: what the Bot may do on its own, each
// kind off by default and up to so many a day; the rest of what it
// proposes waits for the person's 确认. Dangerous approvals, modes and
// rules are never among them.
func (b *bot) grants() {
	group(nui.T("What it may do on its own"), func() {
		nui.SettingRow(nui.T("Standing grants"), nui.T("Off, everything it would change waits for you to confirm. On, it does that kind itself, up to the number a day, and lists it under Handled."), nil)
		for _, kind := range client.GrantKinds {
			title, covers := grantLabel(kind)
			at := func() int { return b.get().Grants.Of(kind) }
			tip := func() string {
				switch n, used := at(), b.at.Get().GrantsUsed[kind]; {
				case n == client.GrantUnlimited:
					return nui.T("{0} · {1} used in the last 24 hours", covers, used)
				case n > 0:
					return nui.T("{0} · {1} of {2} used in the last 24 hours", covers, used, n)
				}
				return covers
			}
			// The tip says what was used: made anew as that changes.
			ui.DynamicOn(tip, func(tip string) {
				tipRow(title, tip, func() {
					smallNumbers(at, []int{0, client.GrantUnlimited, 1, 3, 5, 10, 20}, func(n int) string {
						switch n {
						case 0:
							return nui.T("Ask me")
						case client.GrantUnlimited:
							return nui.T("Allow")
						}
						return nui.T("Up to {0} a day", n)
					}, func(n int) { b.save(func(x *client.SecretarySettings) { x.Grants = x.Grants.With(kind, n) }) })
				})
			})
		}
	})
}
