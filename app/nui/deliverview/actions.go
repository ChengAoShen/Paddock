package deliverview

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// What a deliverable can be passed on with, from its card's menu and the
// viewer's "⋯": sent to an agent of its task (the file attached, as the
// human's message on the bus), exported (the Hub's copy saved where the
// person chooses) and its text copied.

// maxCopy is the largest text copied to the clipboard.
const maxCopy = 1 << 20

// textKind reports whether a deliverable's content is text to copy.
func textKind(d client.Deliverable) bool {
	switch d.Kind {
	case "markdown", "code", "diff", "text":
		return true
	}
	return false
}

// recipients are the agents d can be sent to: its task's.
func recipients(w *client.Workspace, d client.Deliverable) []client.Agent {
	if w == nil || d.TaskID == "" {
		return nil
	}
	var out []client.Agent
	for _, a := range w.Agents {
		if a.TaskID == d.TaskID {
			out = append(out, a)
		}
	}
	return out
}

// shareItems adds send, export and copy to a deliverable's menu.
func shareItems(p *nui.Page, w *client.Workspace, d client.Deliverable, m *nui.Menu) {
	src := p.App.Backend().Source()
	if w != nil && nui.Can(w, "full") {
		if _, ok := src.(client.SessionAPI); ok && !isURL(d) {
			m.Item(nui.T("Share link…")).ID("external-share").Icon("link").OnClick(func() { openShare(p, d.ID) })
		}
		eventMenu(p, w, d, m)
	}
	if _, ok := src.(client.TeamAPI); ok {
		if as := recipients(w, d); len(as) > 0 {
			m.Submenu(nui.T("Send to an agent"), func(m *nui.Menu) {
				for _, a := range as {
					name := cmp.Or(a.Name, a.ID)
					m.Item(name).ID("send:" + a.ID).OnClick(func() { sendTo(p, d, a.ID, name) })
				}
			}).Icon("arrow.up")
		}
	}
	if saver, ok := p.App.Backend().(nui.FileSaver); ok && !isURL(d) {
		m.Item(nui.T("Export…")).ID("export").Icon("download").OnClick(func() { download(p, saver, d) })
	}
	if textKind(d) && d.Size <= maxCopy {
		m.Item(nui.T("Copy contents")).ID("copytext").Icon("content_copy").OnClick(func() { copyContents(p, d) })
	}
}

func copyContents(p *nui.Page, d client.Deliverable) {
	c := ui.Current()
	p.App.Do(func(ctx context.Context, src client.Source) error {
		_, b, err := src.File(ctx, "dlv:"+d.ID)
		if err != nil {
			return err
		}
		if !utf8.Valid(b) {
			return errors.New(nui.T("This file is not text"))
		}
		p.App.Update(func() {
			c.WriteClipboard(string(b))
			p.App.Toast(nui.T("Copied"))
		})
		return nil
	}, nil)
}

// sendTo posts a deliverable to an agent of its task: its file attached
// when it is small enough, else (and for links) its path or address.
func sendTo(p *nui.Page, d client.Deliverable, to, name string) {
	id, task, fname := d.ID, d.TaskID, saveName(d)
	text := nui.T("Deliverable: {0}", Title(d))
	if d.Path != "" && d.Path != Title(d) {
		text += "\n" + d.Path
	}
	attach := !isURL(d) && d.Size <= nui.MaxFile
	p.App.Do(func(ctx context.Context, src client.Source) error {
		ops, ok := src.(client.TeamAPI)
		if !ok {
			return client.ErrUnsupported
		}
		var files []client.FileInput
		if attach {
			_, b, err := src.File(ctx, "dlv:"+id)
			if err != nil {
				return err
			}
			files = append(files, client.FileInput{Name: fname, Data: base64.StdEncoding.EncodeToString(b)})
		}
		return ops.SendTeam(ctx, task, to, text, files...)
	}, func() { p.App.Toast(nui.T("Sent to {0}", name)) })
}

// moreButton is the viewer's "⋯": send, export, copy.
func moreButton(p *nui.Page, now func() client.Deliverable) {
	nui.MenuButton(nui.IconBtn("more", nui.T("More"), 12), func(m *nui.Menu) {
		w, d := p.Workspace(), now()
		m.MaxWidth(280)
		shareItems(p, w, d, m)
		if fp := filePath(w, d); fp != "" {
			m.Item(nui.T("Copy path")).ID("copypath").Icon("content_copy").OnClick(func() { copyText(p, fp) })
		}
		if isURL(d) {
			m.Item(nui.T("Copy link")).ID("copylink").Icon("link").OnClick(func() { copyText(p, d.Path) })
		}
	}, nui.MenuEnd)
}
