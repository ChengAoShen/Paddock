package settings

import (
	"context"
	"strconv"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// secretary is Settings › Secretary Bot: on or off (off by default: nothing
// runs and no quota is used until it is on), its agent program and model,
// what it may do, the briefings, a fresh conversation and its notes.
//
// It is the category Secretary Bot (sections.go).
func secretary(c *ui.Context, p *nui.Page) {
	secretaryBody(c, p)
}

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

func secretaryBody(c *ui.Context, p *nui.Page) {
	w := p.Workspace()
	if w == nil || w.Secretary == nil || !nui.Can(w, "full") {
		return
	}
	s := *w.Secretary
	// What was just set shows while its save runs (nui.Chosen).
	cur := nui.Chosen(p.App, "settings:secretary", s.SecretarySettings)
	save := func(change func(*client.SecretarySettings)) {
		next := cur
		change(&next)
		next.Lang = nui.Lang() // it answers in the app's language
		p.App.DoErr(func(ctx context.Context, src client.Source) error {
			ops, ok := src.(client.WorkspaceAPI)
			if !ok {
				return client.ErrUnsupported
			}
			_, err := ops.SaveSecretary(ctx, next)
			return err
		}, nui.Choose(p.App, "settings:secretary", s.SecretarySettings, next))
	}
	group(c, "", func() {
		nui.SettingRow(c, nui.T("Secretary Bot"), nui.T("Watches every team and tells you what needs you. Off, it uses no quota."), func() {
			on := cur.Enabled
			if !cur.Enabled && s.NeedsSubscription() {
				// No account in the pool (a subscription or an API key):
				// the Hub refuses to turn it on (SPEC-界面 §8), so the switch
				// is grey and the way to one is beside it.
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					nui.Faint(c, nui.T("Add a subscription or an API key to turn it on"))
					if nui.Btn(c, nui.T("Add an account"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
						p.Go("/quotas")
					}
					nui.Toggle(c, &on).Label(nui.T("Turn Secretary Bot on")).Disabled(true).Opacity(0.45)
				})
				return
			}
			if nui.Toggle(c, &on).Label(nui.T("Turn Secretary Bot on")).Changed() {
				save(func(x *client.SecretarySettings) { x.Enabled = on })
			}
		})
		if s.KeyOnly() {
			keyCost(c, w, s, cur, save)
		}
		if !cur.Enabled {
			return
		}
		tipRow(c, nui.T("Agent program"), nui.T("Changing it starts a new conversation. Notes stay."), func() {
			agent := cur.Agent
			var opts []nui.Option
			for _, pr := range w.Programs {
				if pr.Installed {
					opts = append(opts, nui.Option{Value: pr.ID, Label: pr.Name, Logo: pr.Icon})
				}
			}
			if nui.Dropdown(c, &agent, opts, nui.DropdownOpts{Small: true, Placeholder: s.AgentName}).Changed() {
				save(func(x *client.SecretarySettings) { x.Agent, x.Model, x.Effort = agent, "", "" })
			}
		})
		tipRow(c, nui.T("Model"), nui.T("A mid-tier model is plenty"), func() {
			model := cur.Model
			if nui.ModelPicker(c, &model, secretaryModels(w, cur.Agent, s.AgentName), "", 220).Changed() {
				save(func(x *client.SecretarySettings) { x.Model = model })
			}
		})
		if efforts := nui.EffortsOf(secretaryProgram(w, cur.Agent, s.AgentName)); len(efforts) > 0 {
			tipRow(c, nui.T("Reasoning effort"), nui.T("Lower is quicker and spends less"), func() {
				effort := cur.Effort
				opts := []nui.Option{{Value: "", Label: nui.T("Agent's own default")}}
				for _, e := range efforts {
					opts = append(opts, nui.Option{Value: e, Label: nui.T(e)})
				}
				if nui.Dropdown(c.Key("effort"), &effort, opts, nui.DropdownOpts{Small: true}).Changed() {
					save(func(x *client.SecretarySettings) { x.Effort = effort })
				}
			})
		}
		nui.SettingRow(c, nui.T("What it may do"), nui.T("Dangerous operations, modes and rules always stay yours"), func() {
			act := cur.Act
			if act != client.SecretaryAnswer {
				act = client.SecretaryAdvise
			}
			opts := []nui.Option{{Value: client.SecretaryAdvise, Label: nui.T("Advise only")},
				{Value: client.SecretaryAnswer, Label: nui.T("Answer routine approvals and questions")}}
			if nui.Dropdown(c, &act, opts, nui.DropdownOpts{Small: true}).Changed() {
				save(func(x *client.SecretarySettings) { x.Act = act })
			}
		})
		nui.SettingRow(c, nui.T("Stop and resume agents"), "", func() {
			on := cur.Control
			if nui.Toggle(c, &on).Label(nui.T("Let it stop and resume agents")).Changed() {
				save(func(x *client.SecretarySettings) { x.Control = on })
			}
		})
		tipRow(c, nui.T("Brief me"), nui.T("Approvals, messages and failures reach it, and it tells you what matters"), func() {
			on := cur.Brief
			if nui.Toggle(c, &on).Label(nui.T("Turn briefings on")).Changed() {
				save(func(x *client.SecretarySettings) { x.Brief = on })
			}
		})
		if cur.Brief {
			nui.SettingRow(c, nui.T("Briefings an hour, at most"), nui.T("{0} this hour", s.Briefs), func() {
				n := strconv.Itoa(max(cur.HourlyCap, 1))
				var opts []nui.Option
				for _, v := range []string{"5", "10", "20", "40"} {
					opts = append(opts, nui.Option{Value: v, Label: v})
				}
				if nui.Dropdown(c, &n, opts, nui.DropdownOpts{Small: true, Placeholder: n}).Changed() {
					v, _ := strconv.Atoi(n)
					save(func(x *client.SecretarySettings) { x.HourlyCap = v })
				}
			})
		}
		tipRow(c, nui.T("Its conversation"), nui.T("It answers in the app's language and remembers your preferences"), func() {
			ui.Row(c).Gap(8).Children(func() {
				if s.Notes != "" && nui.FilesHere(p.App, w, "") {
					if nui.Btn(c, nui.T("Open notes"), "", nui.BtnDefault, nui.BtnSm).Tooltip(s.Notes).Clicked() {
						c.Services().OpenURL("file://" + s.Notes)
					}
				}
				if s.Session != "" {
					if nui.Btn(c, nui.T("Reset conversation"), "", nui.BtnDefault, nui.BtnSm).Tooltip(nui.T("A fresh conversation, notes kept")).Clicked() {
						p.App.Do(func(ctx context.Context, src client.Source) error {
							ops, ok := src.(client.WorkspaceAPI)
							if !ok {
								return client.ErrUnsupported
							}
							_, err := ops.ResetSecretary(ctx)
							return err
						}, nil)
					}
				}
			})
		})
	})
	if cur.Enabled {
		grants(c, s, cur, save)
	}
	if cur.Enabled && s.NotesPreview != "" {
		// What it keeps in NOTES.md, its memory.
		k := nui.Tok(c)
		nui.Frost(c, ui.Column(c).Padding(10, 14).Radius(nui.RCard).Gap(4).Margin(8, 0, 0, 0)).Label(nui.T("Its notes")).Children(func() {
			nui.Faint(c, nui.T("Its notes")+" · NOTES.md")
			ui.Text(c, s.NotesPreview).FontSize(nui.FSSm).TextColor(k.Text2).MaxLines(8)
		})
	}
}

// keyCost is what the Bot costs where only API keys pay for it (billed
// per token): a rough day's cost on its model, and a cheaper model of its
// program, one press away. Shown before it is turned on, and after.
func keyCost(c *ui.Context, w *client.Workspace, s client.Secretary, cur client.SecretarySettings, save func(func(*client.SecretarySettings))) {
	prog := secretaryProgram(w, cur.Agent, s.AgentName)
	model := cur.Model
	if model == "" {
		model = s.Model
	}
	if model == "" {
		for _, pr := range w.Programs {
			if pr.ID == prog {
				model = pr.Model
			}
		}
	}
	line := nui.T("Only API keys pay for it here: it is billed per token.")
	if usd, ok := client.SecretaryDayCost(model); ok {
		line = nui.T("Only API keys pay for it here: it is billed per token, roughly {0} a day when busy on {1}.", nui.Money(usd), nui.ProgramModelName(model))
	}
	cheap, cheapUSD := client.CheaperSecretaryModel(w, prog, model)
	nui.SettingRow(c, nui.T("What it costs"), line, func() {
		if cheap != "" && nui.Btn(c, nui.T("Use {0} (about {1} a day)", nui.ProgramModelName(cheap), nui.Money(cheapUSD)), "", nui.BtnDefault, nui.BtnSm).Clicked() {
			save(func(x *client.SecretarySettings) { x.Model = cheap })
		}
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
	case "accept":
		return nui.T("Accept reports"), nui.T("Take a done report's work")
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
func grants(c *ui.Context, s client.Secretary, cur client.SecretarySettings, save func(func(*client.SecretarySettings))) {
	group(c, nui.T("What it may do on its own"), func() {
		nui.SettingRow(c, nui.T("Standing grants"), nui.T("Off, everything it would change waits for you to confirm. On, it does that kind itself, up to the number a day, and lists it under Handled."), func() {})
		for _, kind := range client.GrantKinds {
			title, tip := grantLabel(kind)
			n := cur.Grants.Of(kind)
			if used := s.GrantsUsed[kind]; n > 0 {
				tip = nui.T("{0} · {1} of {2} used in the last 24 hours", tip, used, n)
			}
			tipRow(c.Key("grant:"+kind), title, tip, func() {
				v := strconv.Itoa(n)
				opts := []nui.Option{{Value: "0", Label: nui.T("Ask me")}}
				for _, x := range []int{1, 3, 5, 10, 20} {
					opts = append(opts, nui.Option{Value: strconv.Itoa(x), Label: nui.T("Up to {0} a day", x)})
				}
				if nui.Dropdown(c, &v, opts, nui.DropdownOpts{Small: true}).Changed() {
					x, _ := strconv.Atoi(v)
					save(func(st *client.SecretarySettings) { st.Grants = st.Grants.With(kind, x) })
				}
			})
			if kind == "accept" && n > 0 {
				nui.SettingRow(c.Key("grant:accept:scope"), nui.T("Only reviewers' reports"), "", func() {
					on := cur.Grants.AcceptReviewers
					if nui.Toggle(c, &on).Label(nui.T("Only reviewers' reports")).Changed() {
						save(func(st *client.SecretarySettings) { st.Grants.AcceptReviewers = on })
					}
				})
			}
		}
	})
}
