package deliverables

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// A card's menu, the same from its "⋯" and a right-click, and what it
// does: open, show in Finder, copy, open the conversation, download,
// rename (Paddock's name only) and remove from the list (the file stays).

// isURL reports whether a deliverable is a web address.
func isURL(d client.Deliverable) bool {
	return d.Kind == "url" && (strings.HasPrefix(d.Path, "http://") || strings.HasPrefix(d.Path, "https://"))
}

// filePath is a deliverable's file's path on its machine, "" when it is
// not a file (a link, a tool's image): absolute, or
// under its agent's folder.
func filePath(w *client.Workspace, d client.Deliverable) string {
	if d.Path == "" || d.Kind == "url" || strings.Contains(d.Path, "://") {
		return ""
	}
	if filepath.IsAbs(d.Path) || strings.HasPrefix(d.Path, "~/") {
		return d.Path
	}
	for _, a := range w.Agents {
		if a.ID == d.SessionID && a.Dir != "" {
			return filepath.Join(a.Dir, d.Path)
		}
	}
	return d.Path
}

// desktop reports whether the app runs as the desktop app (not a phone,
// not the web page).
func desktop(p *nui.Page) bool {
	pl := p.App.Platform()
	return !pl.Phone && !pl.Browser
}

// onThisMachine reports whether a deliverable's file is on the machine
// the app runs on: the Hub is here and the file is on the Hub's machine.
func onThisMachine(p *nui.Page, w *client.Workspace, d client.Deliverable) bool {
	return desktop(p) && w.Hub.Link == "local" && (d.Device == "" || d.Device == w.Hub.Name) && filePath(w, d) != ""
}

// inBrowser reports whether a deliverable opens in the browser, not in
// the page: links, and web pages on the desktop.
func inBrowser(p *nui.Page, d client.Deliverable) bool {
	return isURL(d) || d.Kind == "html" && desktop(p)
}

// open opens a deliverable: in the browser, or viewed beside the list.
func open(c *ui.Context, p *nui.Page, w *client.Workspace, d client.Deliverable, replace bool) {
	if inBrowser(p, d) {
		openInBrowser(c, p, w, d)
		return
	}
	if replace {
		p.Replace("/deliverables/" + d.ID)
	} else {
		p.Go("/deliverables/" + d.ID)
	}
}

// openInBrowser opens a link, or a web page: its file when it is here,
// else the Hub's copy written to a temporary file.
func openInBrowser(c *ui.Context, p *nui.Page, w *client.Workspace, d client.Deliverable) {
	svc := c.Services()
	if isURL(d) {
		svc.OpenURL(d.Path)
		return
	}
	if fp := filePath(w, d); onThisMachine(p, w, d) && !d.Missing && filepath.IsAbs(fp) {
		svc.OpenURL((&url.URL{Scheme: "file", Path: filepath.ToSlash(fp)}).String())
		return
	}
	id, name, version := d.ID, saveName(d), d.Version
	p.App.Do(func(ctx context.Context, s client.Source) error {
		_, b, err := s.File(ctx, "dlv:"+id)
		if err != nil {
			return err
		}
		dir := filepath.Join(os.TempDir(), "paddock-deliverables", id+"-"+itoa(version))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		to := filepath.Join(dir, filepath.Base(name))
		if !strings.HasSuffix(strings.ToLower(to), ".html") && !strings.HasSuffix(strings.ToLower(to), ".htm") {
			to += ".html"
		}
		if err := os.WriteFile(to, b, 0o600); err != nil {
			return err
		}
		p.App.Update(func() { svc.OpenURL((&url.URL{Scheme: "file", Path: filepath.ToSlash(to)}).String()) })
		return nil
	}, nil)
}

// menu is a deliverable's menu.
func menu(c *ui.Context, p *nui.Page, w *client.Workspace, d client.Deliverable) func(m *ui.Menu) {
	svc := c.Services()
	return func(m *ui.Menu) {
		m.MaxWidth(280)
		item := func(id, icon, label, sub string) *ui.MenuItem {
			return nui.MenuLine(m.Item(label).ID(id), icon, label, sub)
		}
		openLabel := nui.T("Open")
		if inBrowser(p, d) {
			openLabel = nui.T("Open in browser")
		}
		if item("open", "open", openLabel, "").Chosen() {
			open(c, p, w, d, false)
		}
		here := onThisMachine(p, w, d)
		fp := filePath(w, d)
		if here && !d.Missing {
			reveal := nui.T("Show in folder")
			if p.App.Platform().OS == "darwin" {
				reveal = nui.T("Show in Finder")
			}
			if item("reveal", "folder", reveal, "").Chosen() {
				if r, ok := p.App.Backend().(nui.Revealer); ok {
					r.Reveal(expandHome(fp)) // the file, selected
				} else {
					svc.OpenURL("file://" + filepath.Dir(expandHome(fp)))
				}
			}
		}
		if fp != "" {
			if item("copypath", "content_copy", nui.T("Copy path"), "").Chosen() {
				svc.WriteClipboard(fp)
				p.App.Toast(nui.T("Copied"))
			}
		}
		if isURL(d) {
			if item("copylink", "link", nui.T("Copy link"), "").Chosen() {
				svc.WriteClipboard(d.Path)
				p.App.Toast(nui.T("Copied"))
			}
		}
		if d.SessionID != "" && hasAgent(w, d.SessionID) {
			if item("conv", "bubble", nui.T("Open its conversation"), "").Chosen() {
				p.Go("/session/" + d.SessionID)
			}
		}
		m.Separator()
		shareItems(c, p, w, d, m)
		if _, ok := p.App.Backend().Source().(client.SessionAPI); ok {
			m.Separator()
			if item("rename", "rename", nui.T("Rename…"), "").Chosen() {
				pageStateOf(p.App).renaming = renameState{open: true, id: d.ID, value: title(d), agent: d.AgentTitle}
			}
			if item("remove", "xmark", nui.T("Remove from list"), nui.T("The file is not deleted")).Chosen() {
				remove(p, d)
			}
		}
	}
}

func hasAgent(w *client.Workspace, id string) bool {
	for _, a := range w.Agents {
		if a.ID == id {
			return true
		}
	}
	return false
}

func expandHome(p string) string {
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	return p
}

// download saves the Hub's copy of a deliverable where the person
// chooses.
func download(p *nui.Page, saver nui.FileSaver, d client.Deliverable) {
	id, name := d.ID, saveName(d)
	if lf, ok := p.App.Backend().(nui.LocalFiles); ok {
		// streamed to a temporary file, then copied where the person
		// chooses: a large video is never read whole into memory
		key, src := d.ID+"-v"+itoa(d.Version), p.App.Backend().Source()
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), streamTimeout)
			path, err := client.FetchToTemp(ctx, src, "dlv:"+id, key, name)
			cancel()
			to := ""
			if err == nil {
				to, err = lf.SaveFileCopy(path, name)
			}
			p.App.Update(func() {
				switch {
				case err != nil:
					p.App.Toast(nui.ErrText(err))
				case to != "":
					p.App.Toast(nui.T("Saved to {0}", to))
				}
			})
		}()
		return
	}
	p.App.Do(func(ctx context.Context, s client.Source) error {
		_, b, err := s.File(ctx, "dlv:"+id)
		if err != nil {
			return err
		}
		to, err := saver.SaveFile(name, b)
		if err == nil && to != "" {
			p.App.Update(func() { p.App.Toast(nui.T("Saved to {0}", to)) })
		}
		return err
	}, nil)
}

// edit changes what Paddock shows of a deliverable.
func edit(p *nui.Page, id string, e client.DeliverableEdit, then func()) {
	p.App.Do(func(ctx context.Context, s client.Source) error {
		ed, ok := s.(client.SessionAPI)
		if !ok {
			return client.ErrUnsupported
		}
		return ed.EditDeliverable(ctx, id, e)
	}, then)
}

// remove takes a deliverable off the list, with Undo in the toast; the
// file stays.
func remove(p *nui.Page, d client.Deliverable) {
	id, yes := d.ID, true
	if p.Rest == id {
		p.Replace("/deliverables")
	}
	edit(p, id, client.DeliverableEdit{Hidden: &yes}, func() {
		p.App.ToastAction(nui.T("Removed from the list. The file is not deleted."), nui.T("Undo"), func() {
			no := false
			edit(p, id, client.DeliverableEdit{Hidden: &no}, nil)
		})
	})
}

// renameState is the rename dialog's.
type renameState struct {
	open             bool
	id, value, agent string
}

// renameDialog gives a deliverable a name in Paddock; the file keeps its.
func renameDialog(c *ui.Context, p *nui.Page) {
	if !pageStateOf(p.App).renaming.open {
		return
	}
	k := nui.Tok(c)
	save := func() {
		v := strings.TrimSpace(pageStateOf(p.App).renaming.value)
		if v == "" {
			return
		}
		if v == pageStateOf(p.App).renaming.agent {
			v = "" // the agent's own name again
		}
		id := pageStateOf(p.App).renaming.id
		pageStateOf(p.App).renaming.open = false
		edit(p, id, client.DeliverableEdit{Title: &v}, nil)
	}
	nui.Modal(c, &pageStateOf(p.App).renaming.open, nui.T("Rename"), 400, func() {
		in := ui.TextInput(c, &pageStateOf(p.App).renaming.value).AutoFocus().Label(nui.T("Name"))
		if in.Submitted() {
			save()
		}
		ui.Text(c, nui.T("Only changes the name shown here, not the file.")).FontSize(nui.FSSm).TextColor(k.Text2).Wrap()
	}, func() {
		if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
			pageStateOf(p.App).renaming.open = false
		}
		ui.Spacer(c)
		if nui.Btn(c, nui.T("Rename"), "", nui.BtnPrimary, nui.BtnMd).Disabled(strings.TrimSpace(pageStateOf(p.App).renaming.value) == "").Clicked() {
			save()
		}
	})
}
