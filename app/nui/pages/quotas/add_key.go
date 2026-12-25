package quotas

import (
	"context"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// keyPanel adds a coding plan or an API key: the preset's plan or region,
// and the key.
func (f *addForm) keyPanel() {
	x := ui.Untrack(func() client.Preset { x, _ := f.preset(); return x })
	ui.Column().Style(s.Gap(8)).Children(func() {
		if len(x.Plans) > 1 {
			var opts []nui.Option
			for _, pl := range x.Plans {
				opts = append(opts, nui.Option{Value: pl.ID, Label: pl.Name})
			}
			nui.Dropdown(f.planOf, opts, nui.DropdownOpts{Field: true}, f.plan.Set)
		}
		if !x.NoKey {
			nui.TextBox(f.key, nui.T("API key")).Password(true).OnSubmit(func() {
				if ui.Untrack(f.keyed) {
					f.addKey()
				}
			})
			if x.KeysURL != "" {
				nui.Faint(nui.T("Get a key: {0}", x.KeysURL)).Selectable()
			}
		}
		ui.Show(func() bool { return f.err.Get() != "" }, func() { nui.ErrorText(f.err) })
	})
}

// planOf is the plan chosen, the first when none was; "" of a preset with
// one plan.
func (f *addForm) planOf() string {
	if x, _ := f.preset(); f.plan.Get() == "" && len(x.Plans) > 1 {
		return x.Plans[0].ID
	}
	return f.plan.Get()
}

// keyed: there is a key to add, and none being added.
func (f *addForm) keyed() bool {
	x, ok := f.preset()
	return ok && !f.busy.Get() && (x.NoKey || strings.TrimSpace(f.key.Get()) != "")
}

func (f *addForm) addKey() {
	x, _ := f.preset()
	plan, key := f.planOf(), strings.TrimSpace(f.key.Peek())
	f.busy.Set(true)
	f.err.Set("")
	f.p.App.Background(func() {
		id, err := f.api.AddProvider(context.Background(), x.ID, plan, key)
		f.p.App.Update(func() {
			f.busy.Set(false)
			if err != nil {
				f.err.Set(nui.ErrText(err))
				return
			}
			f.note("", id, "")
			f.open.Set(false)
			f.p.App.Toast(nui.T("Added to the pool"))
			f.p.App.Refresh()
		})
	})
}
