package quotas

import (
	"context"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

type externalImportState struct {
	dialog *externalImportDialog
}

type externalImportDialog struct {
	open, scanning, applying bool
	err                      error
	preview                  *client.ExternalScanResult
	checked                  map[string]bool
}

func (st *externalImportState) button(c *ui.Context, p *nui.Page, w *client.Workspace) {
	if _, ok := p.App.Backend().Source().(client.ExternalImporter); !ok || !nui.Can(w, "full") {
		return
	}
	if nui.Btn(c, nui.T("Import from tools…"), "import", nui.BtnDefault, nui.BtnSm).Clicked() {
		d := &externalImportDialog{open: true, scanning: true, checked: map[string]bool{}}
		st.dialog = d
		var result *client.ExternalScanResult
		p.App.DoErr(func(ctx context.Context, s client.Source) error {
			importer, ok := s.(client.ExternalImporter)
			if !ok {
				return client.ErrUnsupported
			}
			var err error
			result, err = importer.ScanExternalConfigs(ctx)
			return err
		}, func(err error) {
			d.scanning, d.err, d.preview = false, err, result
			if result != nil {
				for _, candidate := range result.Candidates {
					d.checked[candidate.ID] = candidate.Status == "new"
				}
			}
		})
	}
}

func (st *externalImportState) view(c *ui.Context, p *nui.Page) {
	d := st.dialog
	if d == nil || !d.open {
		return
	}
	nui.Modal(c, &d.open, nui.T("Import from tools…"), 560, func() {
		nui.Faint(c, nui.T("Read-only scan: original tool files are never modified.")).Wrap()
		if d.scanning {
			nui.Loading(c)
		}
		if d.err != nil {
			nui.ErrorText(c, nui.ErrText(d.err))
		}
		if d.preview == nil {
			return
		}
		if len(d.preview.Candidates) == 0 {
			nui.Faint(c, nui.T("No external providers found"))
		}
		for _, candidate := range d.preview.Candidates {
			d.candidate(c, candidate)
		}
		for _, note := range d.preview.Notes {
			nui.Faint(c, note).Wrap()
		}
	}, func() {
		ui.Box(c).Grow(1)
		if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
			d.open = false
		}
		var ids []string
		if d.preview != nil {
			for _, candidate := range d.preview.Candidates {
				if d.checked[candidate.ID] {
					ids = append(ids, candidate.ID)
				}
			}
		}
		if nui.Btn(c, nui.T("Import selected"), "", nui.BtnPrimary, nui.BtnMd).Disabled(len(ids) == 0 || d.applying).Clicked() && d.open {
			d.apply(p, ids)
		}
	})
}

func (d *externalImportDialog) candidate(c *ui.Context, candidate client.ExternalCandidate) {
	k := nui.Tok(c)
	ui.Row(c.Key(candidate.ID)).Gap(10).AlignItems(ui.Center).Children(func() {
		on := d.checked[candidate.ID]
		if nui.CheckBox(c, &on, nui.T("Select {0}", candidate.Name)).Changed() {
			d.checked[candidate.ID] = on
		}
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, candidate.Name).TextColor(k.Text).FontWeight(600).Wrap()
			nui.Faint(c, candidate.BaseURL).Wrap()
			nui.Faint(c, candidate.Source+" · "+candidate.KeyHint).Wrap()
		})
		if candidate.Status == "new" {
			nui.Pill(c, nui.T("Not in Paddock yet"), nui.ToneOK)
		} else {
			nui.Pill(c, nui.T("Already in Paddock"), nui.ToneGray)
		}
	})
}

func (d *externalImportDialog) apply(p *nui.Page, ids []string) {
	d.applying, d.err = true, nil
	var result *client.ExternalApplyResult
	p.App.DoErr(func(ctx context.Context, s client.Source) error {
		importer, ok := s.(client.ExternalImporter)
		if !ok {
			return client.ErrUnsupported
		}
		var err error
		result, err = importer.ApplyExternalConfigs(ctx, ids)
		return err
	}, func(err error) {
		d.applying, d.err = false, err
		if err == nil {
			d.open = false
			p.App.Toast(nui.T("Imported {0} providers", len(result.Added)))
		}
	})
}
