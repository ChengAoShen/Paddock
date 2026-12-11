package deliverables

import (
	"context"
	"encoding/base64"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// What a deliverable can be passed on with, from its card's menu and the
// viewer's "⋯": sent to an agent of its task (the file attached, as the
// human's message on the bus), exported (the Hub's copy saved where the
// person chooses) and its text copied.

// maxSend is the largest file sent along: bigger ones go as their path.
const maxSend = 32 << 20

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
func shareItems(c *ui.Context, p *nui.Page, w *client.Workspace, d client.Deliverable, m *ui.Menu) {
	svc := c.Services()
	if w != nil && nui.Can(w, "full") {
		if _, ok := p.App.Backend().Source().(client.SessionAPI); ok && !isURL(d) {
			label := nui.T("Share link…")
			if nui.MenuLine(m.Item(label).ID("external-share"), "link", label, "").Chosen() {
				openShares(p, d.ID)
			}
		}
		eventMenu(p, w, d, m)
	}
	if _, ok := p.App.Backend().Source().(client.TeamAPI); ok {
		if as := recipients(w, d); len(as) > 0 {
			label := nui.T("Send to an agent")
			nui.MenuLine(m.Submenu(label, func(m *ui.Menu) {
				for _, a := range as {
					name := nonEmptyStr(a.Name, a.ID)
					if m.Item(name).ID("send:" + a.ID).Chosen() {
						sendTo(p, d, a.ID, name)
					}
				}
			}), "arrow.up", label, "")
		}
	}
	if saver, ok := p.App.Backend().(nui.FileSaver); ok && !isURL(d) {
		if nui.MenuLine(m.Item(nui.T("Export…")).ID("export"), "download", nui.T("Export…"), "").Chosen() {
			download(p, saver, d)
		}
	}
	if textKind(d) && d.Size <= maxCopy {
		if nui.MenuLine(m.Item(nui.T("Copy contents")).ID("copytext"), "content_copy", nui.T("Copy contents"), "").Chosen() {
			id := d.ID
			p.App.Do(func(ctx context.Context, s client.Source) error {
				_, b, err := s.File(ctx, "dlv:"+id)
				if err != nil {
					return err
				}
				if !utf8.Valid(b) {
					return errNotText
				}
				p.App.Update(func() {
					svc.WriteClipboard(string(b))
					p.App.Toast(nui.T("Copied"))
				})
				return nil
			}, nil)
		}
	}
}

// sendTo posts a deliverable to an agent of its task: its file attached
// when it is small enough, else (and for links) its path or address.
func sendTo(p *nui.Page, d client.Deliverable, to, name string) {
	id, task, fname := d.ID, d.TaskID, saveName(d)
	text := nui.T("Deliverable: {0}", title(d))
	if d.Path != "" && d.Path != title(d) {
		text += "\n" + d.Path
	}
	attach := !isURL(d) && d.Size <= maxSend
	p.App.Do(func(ctx context.Context, s client.Source) error {
		ops, ok := s.(client.TeamAPI)
		if !ok {
			return client.ErrUnsupported
		}
		var files []client.FileInput
		if attach {
			_, b, err := s.File(ctx, "dlv:"+id)
			if err != nil {
				return err
			}
			files = append(files, client.FileInput{Name: fname, Data: base64.StdEncoding.EncodeToString(b)})
		}
		return ops.SendTeam(ctx, task, to, text, files...)
	}, func() { p.App.Toast(nui.T("Sent to {0}", name)) })
}

type notText struct{}

func (notText) Error() string { return nui.T("This file is not text") }

var errNotText error = notText{}

func nonEmptyStr(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

// moreButton is the viewer's "⋯": send, export, copy.
func moreButton(c *ui.Context, p *nui.Page, d client.Deliverable) {
	w := p.Workspace()
	k := nui.Tok(c)
	more := ui.ButtonBase(c).Size(26, 26).Radius(nui.RBtn).Center().Shrink(0).TextColor(k.Text2).
		Label(nui.T("More")).Tooltip(nui.T("More"))
	if more.Hovered() {
		more.Background(k.Hover).TextColor(k.Text)
	}
	more.Children(func() { nui.Icon(c, "more", 15) })
	more.PopoverMenuButton(func(m *ui.Menu) {
		m.MaxWidth(280)
		shareItems(c, p, w, d, m)
		if fp := filePath(w, d); fp != "" && w != nil {
			if nui.MenuLine(m.Item(nui.T("Copy path")).ID("copypath"), "content_copy", nui.T("Copy path"), "").Chosen() {
				c.Services().WriteClipboard(fp)
				p.App.Toast(nui.T("Copied"))
			}
		}
		if isURL(d) {
			if nui.MenuLine(m.Item(nui.T("Copy link")).ID("copylink"), "link", nui.T("Copy link"), "").Chosen() {
				c.Services().WriteClipboard(d.Path)
				p.App.Toast(nui.T("Copied"))
			}
		}
	}, nui.MenuLook(c, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd}))
}
