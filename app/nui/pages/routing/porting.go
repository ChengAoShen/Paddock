package routing

import (
	"context"
	"errors"
	"maps"
	"os"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// Export and import of the routing setup (the page's ⋯): one JSON file
// of the custom groups, the automatic groups' customisations, failover,
// account order and aliases; no account, key, usage or log. An import is
// previewed first: what it adds and replaces, and the models this pool
// lacks, each mapped to one it has or skipped. Applied whole or not at
// all, with Undo in the toast.

// ExportName is the file an export is saved as.
const ExportName = "paddock-routing.json"

// portMenu fills the page's ⋯, export and import (nil when the source
// cannot): the button's and the page head's right-click.
func (p *page) portMenu() func(m *nui.Menu) {
	if _, ok := p.App.Backend().Source().(client.QuotaRoutingAPI); !ok {
		return nil
	}
	clip := ui.Current().Clipboard()
	return func(m *nui.Menu) {
		m.Item(nui.T("Export routing…")).Icon("download").Sub(nui.T("Groups and settings, no accounts or keys")).OnClick(func() { p.exportRouting(clip.SetText) })
		m.Item(nui.T("Import routing…")).Icon("import").OnClick(p.importRouting)
	}
}

// exportRouting saves the setup as a file, or, on a phone, copies it.
func (p *page) exportRouting(copy func(string)) {
	var data []byte
	var saved string
	fs, _ := p.App.Backend().(nui.FileSaver)
	if p.Phone {
		fs = nil
	}
	p.App.Do(func(ctx context.Context, src client.Source) error {
		return groupsOf(src, func(api client.QuotaRoutingAPI) (err error) {
			if data, err = api.ExportRouting(ctx); err == nil && fs != nil {
				saved, err = fs.SaveFile(ExportName, data)
			}
			return err
		})
	}, func() {
		switch {
		case fs == nil:
			copy(string(data))
			p.App.Toast(nui.T("Routing copied, paste it where you keep it"))
		case saved != "":
			p.App.Toast(nui.T("Saved to {0}", saved))
		}
	})
}

// importRouting asks for the file; a phone pastes it.
func (p *page) importRouting() {
	fp, ok := p.App.Backend().(nui.FilePicker)
	if !ok || p.Phone {
		p.openImport("", true)
		return
	}
	p.App.Background(func() {
		path, err := fp.ChooseFile(nui.T("Choose a routing file"), []string{"json"})
		if err != nil || path == "" {
			return
		}
		data, err := os.ReadFile(path)
		p.App.Update(func() {
			if err != nil {
				p.App.Toast(nui.ErrText(err))
				return
			}
			p.openImport(string(data), false)
		})
	})
}

// openImport is the import's preview, mapping and apply; paste: the JSON
// is pasted into it.
func (p *page) openImport(file string, paste bool) {
	p.OpenDialog(func(open *ui.Signal[bool]) {
		text, failed := ui.NewSignal(file), ui.NewSignal("")
		mapping := ui.NewSignalFunc(map[string]string{}, maps.Equal)
		pv := ui.NewSignal[*client.ImportPreview](nil)
		preview := func() { // asks what importing the text would do
			data, m := text.Peek(), mapping.Peek()
			var got *client.ImportPreview
			var err error
			p.App.Do(func(ctx context.Context, src client.Source) error {
				err = groupsOf(src, func(api client.QuotaRoutingAPI) (err error) {
					got, err = api.ImportRouting(ctx, []byte(data), m, false)
					return err
				})
				return nil
			}, func() {
				failed.Set("")
				switch {
				case errors.Is(err, client.ErrNotRouting):
					got = nil
					failed.Set(nui.T("This is not a Paddock routing file"))
				case err != nil:
					got = nil
					failed.Set(nui.ErrText(err))
				}
				pv.Set(got)
			})
		}
		ui.Watch(open.Get, func(on, _ bool) {
			if on && file != "" {
				preview()
			}
		})
		apply := func(done func()) {
			data, m := text.Peek(), mapping.Peek()
			p.App.Do(func(ctx context.Context, src client.Source) error {
				return groupsOf(src, func(api client.QuotaRoutingAPI) error {
					_, err := api.ImportRouting(ctx, []byte(data), m, true)
					return err
				})
			}, func() {
				done()
				p.App.ToastAction(nui.T("Routing imported"), nui.T("Undo import"), func() {
					p.App.Do(func(ctx context.Context, src client.Source) error {
						return groupsOf(src, func(api client.QuotaRoutingAPI) error { return api.UndoImport(ctx) })
					}, func() { p.App.Toast(nui.T("Routing is back as it was")) })
				})
			})
		}
		nui.Modal(open, nui.T("Import routing"), 520, func(func()) {
			if paste {
				say(nui.FSSm, nui.Tok().Text2, nui.T("Paste an exported routing file"))
				nui.TextAreaBox(text, "{\"paddock_routing\": 1, …}").Style(s.Font(nui.Mono), s.Height(120))
				nui.Btn(nui.T("Preview"), "", nui.BtnDefault, nui.BtnSm).Style(s.AlignSelf(s.Start)).Disabled(func() bool { return strings.TrimSpace(text.Get()) == "" }).OnClick(preview)
			}
			nui.ShownLine(failed.Get, nil, s.FontSize(nui.FSSm), s.TextColor(nui.Tok().RedFG))
			ui.DynamicOn(pv.Get, func(x *client.ImportPreview) {
				if x != nil {
					p.previewed(x, mapping.Get, func(ref, to string) {
						m := maps.Clone(mapping.Peek())
						m[ref] = to
						mapping.Set(m)
						preview()
					})
				}
			})
		}, func(done func()) {
			nui.Btn(nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).OnClick(done)
			nui.Btn(nui.T("Import"), "", nui.BtnPrimary, nui.BtnMd).Disabled(func() bool { return pv.Get() == nil || !changes(pv.Get()) }).OnClick(func() { apply(done) })
		}, nui.Busy(func() bool { return text.Get() != "" || pv.Get() != nil }))
	})
}

// changes: importing it changes something.
func changes(x *client.ImportPreview) bool {
	return len(x.Added)+len(x.Replaced)+len(x.Strategies)+len(x.Aliases) > 0 || x.Failover != ""
}

// previewed is what an import would do; mapped are the models chosen for
// those this pool lacks, choose sets one.
func (p *page) previewed(x *client.ImportPreview, mapped func() map[string]string, choose func(ref, to string)) {
	k := nui.Tok()
	mono := s.Of(s.Font(nui.Mono), s.FontSize(nui.FSSm))
	list := func(label string, ids []string) {
		if len(ids) == 0 {
			return
		}
		ui.Row().Style(s.Gap(8)).Children(func() {
			ui.Text(label).Style(s.FontSize(nui.FSSm), s.FontWeight(600), s.TextColor(k.Text), s.Width(110), s.NoShrink(true))
			ui.Text("group/"+strings.Join(ids, ", group/")).Style(mono, s.TextColor(k.Text2), s.Shrink(1), s.MinWidth(0))
		})
	}
	head := func(text string) {
		ui.Text(text).Style(s.FontSize(nui.FSSm), s.FontWeight(600), s.TextColor(k.Text), s.Margin(6, 0, 0, 0))
	}
	list(nui.T("Adds"), x.Added)
	list(nui.T("Replaces"), x.Replaced)
	list(nui.T("Unchanged"), x.Same)
	list(nui.T("Left out"), x.Dropped)
	if len(x.NoAccount) > 0 {
		head(nui.T("Candidates left out: their account is not on this machine"))
		for _, m := range x.NoAccount {
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Text(m.Ref+" · "+m.Account).Style(mono, s.TextColor(k.Text), s.Shrink(1), s.MinWidth(0), s.SingleLine(true))
				ui.Text("group/"+m.Group).Style(mono, s.TextColor(k.Text2), s.NoShrink(true))
			})
		}
	}
	if x.Failover != "" {
		say(nui.FSSm, k.Text2, nui.T("Switching accounts becomes {0}", nui.T(failoverName[x.Failover])))
	}
	if !changes(x) {
		say(nui.FSSm, k.Text3, nui.T("Nothing would change"))
	}
	if len(x.Missing) == 0 {
		return
	}
	head(nui.T("Not in this pool: choose a model for each, or skip it"))
	models := nui.PickList(p.Page, func(w *client.Workspace) []client.ModelInfo { return w.Models })
	for _, m := range x.Missing {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Text(m.Ref).Style(mono, s.TextColor(k.Text), s.SingleLine(true))
				nui.Faint(nui.T("used by {0}", "group/"+strings.Join(m.Groups, ", group/"))).Style(s.SingleLine(true))
			})
			nui.ModelPicker(func() string { return mapped()[m.Ref] }, models, nui.T("Skip"), 220, func(v string) { choose(m.Ref, v) })
		})
	}
}

// failoverName are the failover settings' names, English.
var failoverName = map[string]string{"on": "On", "quota": "Only when out of quota", "off": "Off"}
