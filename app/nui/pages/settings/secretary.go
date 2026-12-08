package settings

import (
	"context"
	"strconv"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// secretary is Settings › Secretary: on or off (off by default: nothing
// runs and no quota is used until it is on), its agent program and model,
// what it may do, the briefings, a fresh conversation and its notes.
func secretary(c *ui.Context, p *nui.Page) {
	w := p.Workspace()
	if w == nil || w.Secretary == nil || !nui.Can(w, "full") {
		return
	}
	s := *w.Secretary
	cur := s.SecretarySettings
	save := func(change func(*client.SecretarySettings)) {
		next := cur
		change(&next)
		next.Lang = nui.Lang() // it answers in the app's language
		p.App.Do(func(ctx context.Context, src client.Source) error {
			ops, ok := src.(client.SecretaryOps)
			if !ok {
				return client.ErrUnsupported
			}
			_, err := ops.SaveSecretary(ctx, next)
			return err
		}, nil)
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		nui.SecretaryAvatar(c, 22)
		nui.GroupHead(c, nui.T("Secretary Bot"))
	})
	nui.CardList(c, func() {
		nui.SettingRow(c, nui.T("Secretary Bot"), nui.T("Secretary Bot is one standing conversation that keeps an eye on every team on this Hub for you: what needs you, suggestions on approvals. Off, nothing runs and no quota is used."), func() {
			on := cur.Enabled
			if nui.Toggle(c, &on).Label(nui.T("Turn Secretary Bot on")).Changed() {
				save(func(x *client.SecretarySettings) { x.Enabled = on })
			}
		})
		if !cur.Enabled {
			return
		}
		nui.SettingRow(c, nui.T("Agent program"), nui.T("Another program starts a new conversation; its notes stay."), func() {
			agent := cur.Agent
			var opts []nui.Option
			for _, pr := range w.Programs {
				if pr.Installed {
					opts = append(opts, nui.Option{Value: pr.ID, Label: pr.Name, Logo: pr.Icon})
				}
			}
			if nui.Dropdown(c, &agent, opts, nui.DropdownOpts{Small: true, Placeholder: s.AgentName}).Changed() {
				save(func(x *client.SecretarySettings) { x.Agent, x.Model = agent, "" })
			}
		})
		nui.SettingRow(c, nui.T("Model"), nui.T("A mid-tier model is plenty; the model pill in its conversation changes it too."), func() {
			model := cur.Model
			if nui.ModelPicker(c, &model, w.Models, "", 220).Changed() {
				save(func(x *client.SecretarySettings) { x.Model = model })
			}
		})
		nui.SettingRow(c, nui.T("What it may do"), nui.T("Never a dangerous operation, a permission mode or a rule: those stay yours."), func() {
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
		nui.SettingRow(c, nui.T("Brief me"), nui.T("New approvals, messages to you and agents that fail reach it, at most once a minute, so it can tell you what matters."), func() {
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
		nui.SettingRow(c, nui.T("Its conversation"), nui.T("It answers in the app's language and keeps what you prefer in NOTES.md, which a fresh conversation keeps."), func() {
			ui.Row(c).Gap(8).Children(func() {
				if s.Notes != "" && !p.App.Platform().Phone && w.Hub.Link == "local" {
					if nui.Btn(c, nui.T("Open notes"), "", nui.BtnDefault, nui.BtnSm).Tooltip(s.Notes).Clicked() {
						c.Services().OpenURL("file://" + s.Notes)
					}
				}
				if s.Session != "" {
					if nui.Btn(c, nui.T("Reset conversation"), "", nui.BtnDefault, nui.BtnSm).Tooltip(nui.T("A fresh conversation; its notes stay")).Clicked() {
						p.App.Do(func(ctx context.Context, src client.Source) error {
							ops, ok := src.(client.SecretaryOps)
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
