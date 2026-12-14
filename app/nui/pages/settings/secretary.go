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
				// No subscription account in the pool: the Hub refuses to
				// turn it on (SPEC-界面 §8), so the switch is grey and the
				// way to one is beside it.
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					nui.Faint(c, nui.T("Add a subscription to turn it on"))
					if nui.Btn(c, nui.T("Add subscription"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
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
				if s.Notes != "" && !p.App.Platform().Phone && w.Hub.Link == "local" {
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
	if cur.Enabled && s.NotesPreview != "" {
		// What it keeps in NOTES.md, its memory.
		k := nui.Tok(c)
		nui.Frost(c, ui.Column(c).Padding(10, 14).Radius(nui.RCard).Gap(4).Margin(8, 0, 0, 0)).Label(nui.T("Its notes")).Children(func() {
			nui.Faint(c, nui.T("Its notes")+" · NOTES.md")
			ui.Text(c, s.NotesPreview).FontSize(nui.FSSm).TextColor(k.Text2).MaxLines(8)
		})
	}
}
