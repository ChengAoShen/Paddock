package routing

import (
	"context"
	"fmt"
	"os"
	"strings"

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

type importState struct {
	open    bool
	paste   bool   // the phone: the JSON pasted
	text    string // the file's JSON
	pv      *client.ImportPreview
	mapping map[string]string
	err     string
}

// moreMenu is the page's ⋯: export and import.
func moreMenu(c *ui.Context, p *nui.Page, w *client.Workspace, im *importState) {
	if fill := portMenu(c, p, im); fill != nil {
		nui.IconBtn(c, "more", nui.T("More"), 18).PopoverMenuButton(fill, nui.PlainLook(c))
	}
}

// portMenu fills that menu (nil when the source cannot export): the ⋯'s
// and the page head's right-click.
func portMenu(c *ui.Context, p *nui.Page, im *importState) func(m *ui.Menu) {
	if _, ok := p.App.Backend().Source().(client.QuotaRoutingAPI); !ok {
		return nil
	}
	svc := c.Services()
	return func(m *ui.Menu) {
		if nui.MenuLine(m.Item(nui.T("Export routing…")), "download", nui.T("Export routing…"), nui.T("Groups and settings, no accounts or keys")).Chosen() {
			exportRouting(p, svc)
		}
		if nui.MenuLine(m.Item(nui.T("Import routing…")), "import", nui.T("Import routing…"), "").Chosen() {
			*im = importState{mapping: map[string]string{}}
			if fp, ok := p.App.Backend().(nui.FilePicker); ok && !p.Phone {
				go func() {
					path, err := fp.ChooseFile(nui.T("Choose a routing file"), []string{"json"})
					if err != nil || path == "" {
						return
					}
					b, err := os.ReadFile(path)
					p.App.Update(func() {
						if err != nil {
							p.App.Toast(nui.ErrText(err))
							return
						}
						im.open, im.text = true, string(b)
						previewImport(p, im)
					})
				}()
				return
			}
			im.open, im.paste = true, true
		}
	}
}

func exportRouting(p *nui.Page, svc ui.Services) {
	var data []byte
	var saved string
	fs, _ := p.App.Backend().(nui.FileSaver)
	if p.Phone {
		fs = nil
	}
	p.App.Do(func(ctx context.Context, s client.Source) error {
		var err error
		if data, err = s.(client.QuotaRoutingAPI).ExportRouting(ctx); err != nil {
			return err
		}
		if fs != nil {
			saved, err = fs.SaveFile(ExportName, data)
		}
		return err
	}, func() {
		switch {
		case fs == nil:
			svc.WriteClipboard(string(data))
			p.App.Toast(nui.T("Routing copied, paste it where you keep it"))
		case saved != "":
			p.App.Toast(nui.T("Saved to {0}", saved))
		}
	})
}

// previewImport asks what importing im.text would do.
func previewImport(p *nui.Page, im *importState) {
	text, mapping := im.text, im.mapping
	var pv *client.ImportPreview
	var err error
	run := func(ctx context.Context, s client.Source) error {
		pv, err = s.(client.QuotaRoutingAPI).ImportRouting(ctx, []byte(text), mapping, false)
		return nil
	}
	p.App.Do(run, func() {
		im.pv, im.err = pv, ""
		if err != nil {
			im.pv, im.err = nil, nui.ErrText(err)
			if err == client.ErrNotRouting {
				im.err = nui.T("This is not a Paddock routing file")
			}
		}
	})
}

// importDialog is the import's preview, mapping and apply.
func importDialog(c *ui.Context, p *nui.Page, w *client.Workspace, im *importState) {
	if !im.open {
		return
	}
	k := nui.Tok(c)
	nui.Modal(c, &im.open, nui.T("Import routing"), 520, func() {
		if im.paste {
			ui.Text(c, nui.T("Paste an exported routing file")).FontSize(nui.FSSm).TextColor(k.Text2)
			nui.TextAreaBox(c, &im.text, "{\"paddock_routing\": 1, …}").Font(nui.Mono).Height(120)
			if nui.Btn(c, nui.T("Preview"), "", nui.BtnDefault, nui.BtnSm).AlignSelf(ui.Start).Disabled(strings.TrimSpace(im.text) == "").Clicked() {
				previewImport(p, im)
			}
		}
		if im.err != "" {
			ui.Text(c, im.err).FontSize(nui.FSSm).TextColor(k.RedFG)
		}
		pv := im.pv
		if pv == nil {
			return
		}
		list := func(label string, ids []string) {
			if len(ids) == 0 {
				return
			}
			ui.Row(c.Key(label)).Gap(8).Children(func() {
				ui.Text(c, nui.T(label)).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).Width(110).Shrink(0)
				ui.Text(c, "group/"+strings.Join(ids, ", group/")).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text2).Shrink(1).MinWidth(0)
			})
		}
		list("Adds", pv.Added)
		list("Replaces", pv.Replaced)
		list("Unchanged", pv.Same)
		list("Left out", pv.Dropped)
		if len(pv.NoAccount) > 0 {
			ui.Text(c, nui.T("Candidates left out: their account is not on this machine")).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).Margin(6, 0, 0, 0)
			for i, m := range pv.NoAccount {
				ui.Row(c.Key(fmt.Sprint("noacct", i))).Gap(8).Children(func() {
					ui.Text(c, m.Ref+" · "+m.Account).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text).Shrink(1).MinWidth(0).SingleLine()
					ui.Text(c, "group/"+m.Group).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text2).Shrink(0)
				})
			}
		}
		if pv.Failover != "" {
			ui.Text(c, nui.T("Switching accounts becomes {0}", nui.T(failoverName[pv.Failover]))).FontSize(nui.FSSm).TextColor(k.Text2)
		}
		if len(pv.Added)+len(pv.Replaced) == 0 && pv.Failover == "" && len(pv.Strategies)+len(pv.Aliases) == 0 {
			ui.Text(c, nui.T("Nothing would change")).FontSize(nui.FSSm).TextColor(k.Text3)
		}
		if len(pv.Missing) > 0 {
			ui.Text(c, nui.T("Not in this pool: choose a model for each, or skip it")).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).Margin(6, 0, 0, 0)
			for _, m := range pv.Missing {
				ui.Row(c.Key(fmt.Sprint("miss", m.Ref))).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Children(func() {
						ui.Text(c, m.Ref).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text).SingleLine()
						nui.Faint(c, nui.T("used by {0}", "group/"+strings.Join(m.Groups, ", group/"))).SingleLine()
					})
					v := im.mapping[m.Ref]
					if nui.ModelPicker(c, &v, w.Models, nui.T("Skip"), 220).Changed() {
						im.mapping[m.Ref] = v
						previewImport(p, im)
					}
				})
			}
		}
	}, func() {
		ui.Box(c).Grow(1)
		if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
			*im = importState{}
		}
		ok := im.pv != nil && len(im.pv.Added)+len(im.pv.Replaced) > 0 || im.pv != nil && (im.pv.Failover != "" || len(im.pv.Strategies)+len(im.pv.Aliases) > 0)
		if nui.Btn(c, nui.T("Import"), "", nui.BtnPrimary, nui.BtnMd).Disabled(!ok).Clicked() && ok {
			text, mapping := im.text, im.mapping
			p.App.Do(func(ctx context.Context, s client.Source) error {
				_, err := s.(client.QuotaRoutingAPI).ImportRouting(ctx, []byte(text), mapping, true)
				return err
			}, func() {
				*im = importState{}
				p.App.ToastAction(nui.T("Routing imported"), nui.T("Undo import"), func() {
					p.App.Do(func(ctx context.Context, s client.Source) error {
						return s.(client.QuotaRoutingAPI).UndoImport(ctx)
					}, func() { p.App.Toast(nui.T("Routing is back as it was")) })
				})
			})
		}
	}, nui.Busy(im.text != "" || im.pv != nil))
}

// failoverName are the failover settings' names, English.
var failoverName = map[string]string{"on": "On", "quota": "Only when out of quota", "off": "Off"}
