package agents

import (
	"context"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// openSetup sets an agent up one of the ways the defaults offer
// (route.go): through the quota pool (a model of it; Paddock points the
// agent's own config at the gateway, backed up), or direct on its own
// sign-in. Not for Claude Code and Codex: they need none. done runs once it
// is set up.
func openSetup(p *nui.Page, pr client.Program, done func()) {
	p.OpenDialog(func(open *ui.Signal[bool]) {
		k := nui.Tok()
		mode, model := ui.NewSignal(wayPool), ui.NewSignal("")
		loaded, busy, failed := ui.NewSignal(false), ui.NewSignal(false), ui.NewSignal("")
		cur, set := ui.NewSignal[*client.AgentSetup](nil), ui.NewSignal[*client.AgentSetup](nil) // as it is; as it was set
		ask := func(do func(ops client.LocalAgents) (*client.AgentSetup, error), then func(*client.AgentSetup)) {
			busy.Set(true)
			failed.Set("")
			ops, ok := p.App.Backend().Source().(client.LocalAgents)
			p.App.Background(func() {
				var v *client.AgentSetup
				err := client.ErrUnsupported
				if ok {
					v, err = do(ops)
				}
				p.App.Update(func() {
					busy.Set(false)
					loaded.Set(true)
					if err != nil {
						failed.Set(nui.ErrText(err))
						return
					}
					then(v)
				})
			})
		}
		ui.Watch(open.Get, func(on, _ bool) {
			if !on {
				return
			}
			ask(func(ops client.LocalAgents) (*client.AgentSetup, error) {
				return ops.AgentSetup(context.Background(), pr.ID)
			}, func(v *client.AgentSetup) {
				cur.Set(v)
				if v != nil {
					if v.Mode != "" {
						mode.Set(v.Mode)
					}
					model.Set(v.Model)
				}
			})
		})
		apply := func() {
			way, m := mode.Peek(), ""
			if way == wayPool {
				m = model.Peek()
			}
			ask(func(ops client.LocalAgents) (*client.AgentSetup, error) {
				return ops.SetUpAgent(context.Background(), pr.ID, way, m)
			}, func(v *client.AgentSetup) {
				set.Set(v)
				p.App.Reload(setupKey(pr.ID))
				if done != nil {
					done()
				}
				p.App.Refresh()
			})
		}
		pool := func() bool { return mode.Get() == wayPool }
		choice := func(way, title, body string) {
			kit.Choice(func() bool { return mode.Get() == way }, "", title, body, func() { mode.Set(way) })
		}
		small := s.Of(s.FontSize(nui.FSSm), s.TextColor(k.Text3))
		nui.Modal(open, nui.T("Set up {0}", pr.Name), 560, func(func()) {
			ui.Column().Style(s.Gap(8)).Children(func() {
				ui.Show(func() bool { return !loaded.Get() }, func() { ui.Spinner().Style(s.Width(16), s.Height(16)) })
				ui.DynamicOn(set.Get, func(v *client.AgentSetup) {
					if v == nil {
						return
					}
					title := nui.T("Own sign-in")
					if v.Mode == wayPool {
						title = nui.T("Quota pool · {0}", v.Model)
					}
					ui.Text(title).Style(s.FontWeight(600), s.TextColor(k.Text))
					if len(v.Changes) == 0 {
						ui.Text(nui.T("Its own settings needed no change.")).Style(small)
						return
					}
					ui.Text(nui.T("Changed, with a backup:")).Style(small)
					for _, ch := range v.Changes {
						ui.Text(ch).Style(s.Font(nui.Mono), s.FontSize(nui.FSXs), s.TextColor(k.Text2)).Selectable()
					}
				})
				ui.Show(func() bool { return loaded.Get() && set.Get() == nil }, func() {
					choice(wayPool, nui.T("Quota pool"), wayLine(wayPool)+" "+nui.T("Pick the model it starts with."))
					ui.Show(pool, func() {
						ui.Row().Style(s.Padding(0, 0, 0, 4)).Children(func() {
							nui.ModelPicker(model, nui.PickList(p, func(w *client.Workspace) []client.ModelInfo { return w.Models }), "", 320, nil)
						})
					})
					choice(wayDirect, nui.T("Own sign-in"), wayLine(wayDirect))
					nui.ShownLine(func() string {
						switch v := cur.Get(); {
						case v == nil:
							return ""
						case !v.Wireable:
							return v.Note
						case pool():
							return nui.T("Paddock changes its settings to use the pool and keeps a backup")
						case v.Wired:
							return nui.T("Paddock puts its settings back as they were")
						}
						return ""
					}, nil, s.FontSize(nui.FSXs), s.TextColor(k.Text3))
				})
				ui.Show(func() bool { return failed.Get() != "" }, func() { nui.ErrorText(failed) })
			})
		}, func(done func()) {
			ui.Show(func() bool { return set.Get() != nil }, func() { nui.Btn(nui.T("Done"), "", nui.BtnPrimary, nui.BtnMd).OnClick(done) }, func() {
				nui.Btn(nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).OnClick(done)
				nui.Btn(func() string {
					if busy.Get() && loaded.Get() {
						return "…"
					}
					return nui.T("Apply")
				}, "", nui.BtnPrimary, nui.BtnMd).Disabled(func() bool { return busy.Get() || cur.Get() == nil || pool() && model.Get() == "" }).OnClick(apply)
			})
		})
	})
}
