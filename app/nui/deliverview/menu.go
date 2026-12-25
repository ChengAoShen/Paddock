package deliverview

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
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
	if w == nil {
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
// the app runs on: the desktop app on the machine that made it.
func onThisMachine(p *nui.Page, w *client.Workspace, d client.Deliverable) bool {
	return desktop(p) && nui.FilesHere(p.App, w, d.Device) && filePath(w, d) != ""
}

// inBrowser reports whether a deliverable opens in the browser, not in
// the page: links, and web pages on the desktop.
func inBrowser(p *nui.Page, d client.Deliverable) bool {
	return isURL(d) || d.Kind == "html" && desktop(p)
}

// Open opens a deliverable: in the browser, or viewed beside the list.
func Open(p *nui.Page, d client.Deliverable, replace bool) {
	switch {
	case inBrowser(p, d):
		OpenInBrowser(p, d)
	case replace:
		p.Replace("/deliverables/" + d.ID)
	default:
		p.Go("/deliverables/" + d.ID)
	}
}

func fileURL(path string) string {
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
}

// OpenInBrowser opens a link, or a web page: its file when it is here,
// else the Hub's copy written to a temporary file.
func OpenInBrowser(p *nui.Page, d client.Deliverable) {
	c, w := ui.Current(), p.Workspace()
	if isURL(d) {
		c.OpenURL(d.Path)
		return
	}
	if fp := filePath(w, d); onThisMachine(p, w, d) && !d.Missing && filepath.IsAbs(fp) {
		c.OpenURL(fileURL(fp))
		return
	}
	p.App.Do(func(ctx context.Context, src client.Source) error {
		_, b, err := src.File(ctx, "dlv:"+d.ID)
		if err != nil {
			return err
		}
		dir := filepath.Join(os.TempDir(), "paddock-deliverables", d.ID+"-"+strconv.Itoa(d.Version))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		to := filepath.Join(dir, filepath.Base(saveName(d)))
		if ext := strings.ToLower(filepath.Ext(to)); ext != ".html" && ext != ".htm" {
			to += ".html"
		}
		if err := os.WriteFile(to, b, 0o600); err != nil {
			return err
		}
		p.App.Update(func() { c.OpenURL(fileURL(to)) })
		return nil
	}, nil)
}

// Menu is a deliverable's "⋯" and right-click menu.
func Menu(p *nui.Page, d client.Deliverable) func(m *nui.Menu) {
	return func(m *nui.Menu) {
		w := p.Workspace()
		m.MaxWidth(280)
		openLabel := nui.T("Open")
		if inBrowser(p, d) {
			openLabel = nui.T("Open in browser")
		}
		m.Item(openLabel).ID("open").Icon("open").OnClick(func() { Open(p, d, false) })
		fp := filePath(w, d)
		if onThisMachine(p, w, d) && !d.Missing {
			label := nui.T("Show in folder")
			if p.App.Platform().OS == "darwin" {
				label = nui.T("Show in Finder")
			}
			m.Item(label).ID("reveal").Icon("folder").OnClick(func() {
				if r, ok := p.App.Backend().(nui.Revealer); ok {
					r.Reveal(expandHome(fp)) // the file, selected
				} else {
					ui.Current().OpenURL(fileURL(filepath.Dir(expandHome(fp))))
				}
			})
		}
		if fp != "" {
			m.Item(nui.T("Copy path")).ID("copypath").Icon("content_copy").OnClick(func() { copyText(p, fp) })
		}
		if isURL(d) {
			m.Item(nui.T("Copy link")).ID("copylink").Icon("link").OnClick(func() { copyText(p, d.Path) })
		}
		if d.SessionID != "" && hasAgent(w, d.SessionID) {
			m.Item(nui.T("Open its conversation")).ID("conv").Icon("bubble").OnClick(func() { p.Go("/session/" + d.SessionID) })
		}
		m.Separator()
		shareItems(p, w, d, m)
		if _, ok := p.App.Backend().Source().(client.SessionAPI); ok {
			m.Separator()
			m.Item(nui.T("Rename…")).ID("rename").Icon("rename").OnClick(func() { rename(p, d) })
			m.Item(nui.T("Remove from list")).ID("remove").Icon("xmark").Sub(nui.T("The file is not deleted")).OnClick(func() { remove(p, d) })
		}
	}
}

func hasAgent(w *client.Workspace, id string) bool {
	if w == nil {
		return false
	}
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
	id, name, ref := d.ID, saveName(d), client.DeliverableRef(d)
	if lf, ok := p.App.Backend().(nui.LocalFiles); ok {
		// streamed to a temporary file, then copied where the person
		// chooses: a large video is never read whole into memory
		key, src := d.ID+"-v"+strconv.Itoa(d.Version), p.App.Backend().Source()
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), streamTimeout)
			path, err := client.FetchToTemp(ctx, src, ref, key, name)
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

// rename gives a deliverable a name in Paddock; the file keeps its.
func rename(p *nui.Page, d client.Deliverable) {
	p.App.OpenDialog(func(open *ui.Signal[bool]) {
		name := ui.NewSignal(Title(d))
		typed := func() string { return strings.TrimSpace(name.Get()) }
		save := func(done func()) {
			v := typed()
			if v == "" {
				return
			}
			if v == d.AgentTitle {
				v = "" // the agent's own name again
			}
			done()
			edit(p, d.ID, client.DeliverableEdit{Title: &v}, nil)
		}
		nui.Modal(open, nui.T("Rename"), 400, func(done func()) {
			ui.TextInput(name).OnSubmit(func() { save(done) }).AutoFocus().Label(nui.T("Name"))
			nui.Note(nui.T("Only changes the name shown here, not the file."))
		}, func(done func()) {
			nui.Btn(nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).OnClick(done)
			nui.Btn(nui.T("Rename"), "", nui.BtnPrimary, nui.BtnMd).Disabled(func() bool { return typed() == "" }).OnClick(func() { save(done) })
		})
	})
}
