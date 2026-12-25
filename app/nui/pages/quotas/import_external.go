package quotas

import (
	"context"
	"maps"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// importButton scans the setups of other tools (CC Switch, Claude Code…)
// and offers what Paddock does not have.
func (p *page) importButton() {
	if _, ok := p.App.Backend().Source().(client.ExternalImporter); ok {
		nui.Btn(nui.T("Import from tools…"), "import", nui.BtnDefault, nui.BtnSm).OnClick(p.openImport)
	}
}

func (p *page) openImport() {
	p.OpenDialog(func(open *ui.Signal[bool]) {
		scanning, applying, failed := ui.NewSignal(true), ui.NewSignal(false), ui.NewSignal("")
		found := ui.NewSignal[*client.ExternalScanResult](nil)
		checked := ui.NewSignalFunc(map[string]bool{}, maps.Equal)
		importer := func(src client.Source, fn func(client.ExternalImporter) error) error {
			if im, ok := src.(client.ExternalImporter); ok {
				return fn(im)
			}
			return client.ErrUnsupported
		}
		fail := func(err error) {
			failed.Set("")
			if err != nil {
				failed.Set(nui.ErrText(err))
			}
		}
		ui.Watch(open.Get, func(on, _ bool) {
			if !on {
				return
			}
			var res *client.ExternalScanResult
			p.App.DoErr(func(ctx context.Context, src client.Source) error {
				return importer(src, func(im client.ExternalImporter) (err error) { res, err = im.ScanExternalConfigs(ctx); return err })
			}, func(err error) {
				scanning.Set(false)
				fail(err)
				if res == nil {
					return
				}
				on := map[string]bool{}
				for _, x := range res.Candidates {
					on[x.ID] = x.Status == "new"
				}
				checked.Set(on)
				found.Set(res)
			})
		})
		ids := func() []string {
			var out []string
			if r := found.Get(); r != nil {
				for _, x := range r.Candidates {
					if checked.Get()[x.ID] {
						out = append(out, x.ID)
					}
				}
			}
			return out
		}
		candidate := func(x client.ExternalCandidate) {
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				nui.CheckBox(func() bool { return checked.Get()[x.ID] }, nui.T("Select {0}", x.Name), func(on bool) {
					m := maps.Clone(checked.Peek())
					m[x.ID] = on
					checked.Set(m)
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					ui.Text(x.Name).Style(s.TextColor(nui.Tok().Text), s.FontWeight(600))
					nui.Faint(x.BaseURL)
					nui.Faint(x.Source + " · " + x.KeyHint)
				})
				if x.Status == "new" {
					nui.Pill(nui.T("Not in Paddock yet"), nui.ToneOK)
				} else {
					nui.Pill(nui.T("Already in Paddock"), nui.ToneGray)
				}
			})
		}
		nui.Modal(open, nui.T("Import from tools…"), 560, func(func()) {
			nui.Faint(nui.T("Read-only scan: original tool files are never modified."))
			ui.Show(scanning, func() { nui.Loading() })
			ui.Show(func() bool { return failed.Get() != "" }, func() { nui.ErrorText(failed) })
			ui.DynamicOn(found.Get, func(r *client.ExternalScanResult) {
				if r == nil {
					return
				}
				if len(r.Candidates) == 0 {
					nui.Faint(nui.T("No external providers found"))
				}
				for _, x := range r.Candidates {
					candidate(x)
				}
				for _, note := range r.Notes {
					nui.Faint(note)
				}
			})
		}, func(done func()) {
			nui.Btn(nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).OnClick(done)
			nui.Btn(nui.T("Import selected"), "", nui.BtnPrimary, nui.BtnMd).Disabled(func() bool { return len(ids()) == 0 || applying.Get() }).OnClick(func() {
				applying.Set(true)
				pick := ids()
				var res *client.ExternalApplyResult
				p.App.DoErr(func(ctx context.Context, src client.Source) error {
					return importer(src, func(im client.ExternalImporter) (err error) {
						res, err = im.ApplyExternalConfigs(ctx, pick)
						return err
					})
				}, func(err error) {
					applying.Set(false)
					fail(err)
					if err == nil {
						done()
						p.App.Toast(nui.T("Imported {0} providers", len(res.Added)))
					}
				})
			})
		})
	})
}
