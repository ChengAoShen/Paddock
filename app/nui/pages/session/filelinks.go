package session

import (
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// pagePath is the app path a link of the text names: only when its first
// segment is a page of the app. A path like /Users/me/out.mp4 is a file,
// never a page (it would land on the page that is not there).
func pagePath(link string) (string, bool) {
	to := strings.TrimPrefix(link, "#")
	if !strings.HasPrefix(to, "/") || strings.HasPrefix(to, "//") {
		return "", false
	}
	if to == "/" {
		return to, true
	}
	head := to[1:]
	if i := strings.IndexAny(head, "/?#"); i >= 0 {
		head = head[:i]
	}
	if head == "" {
		return "", false
	}
	if _, ok := nui.Lookup(head); !ok {
		return "", false
	}
	return to, true
}

// linkedFile is the file a link of the text names: a file:// link, an
// absolute or ~/ path, or a path relative to the conversation's
// directory; "" when it names none (a web link, an anchor).
func linkedFile(dir, link string) string {
	if rest, ok := strings.CutPrefix(link, "file://"); ok {
		if u, err := url.Parse(link); err == nil && u.Path != "" {
			return u.Path
		}
		return rest
	}
	if link == "" || strings.HasPrefix(link, "#") || strings.HasPrefix(link, "//") || strings.Contains(link, "://") {
		return ""
	}
	if strings.HasPrefix(link, "/") || strings.HasPrefix(link, "~/") {
		return link
	}
	if i := strings.IndexByte(link, ':'); i > 0 && !strings.ContainsAny(link[:i], "/.") {
		return "" // mailto:, tel:, a scheme of its own
	}
	if dir == "" {
		return ""
	}
	return path.Join(dir, link)
}

// filesHere says a conversation's files are on this machine: a desktop
// app of the Hub on it, the conversation on the Hub's own machine.
func filesHere(p *nui.Page, w *client.Workspace, device string) bool {
	pl := p.App.Platform()
	if pl.Phone || pl.Browser || w == nil || w.Hub.Link != "local" {
		return false
	}
	return device == "" || device == w.Hub.Name
}

// openFile answers a click on a file that is no deliverable: on this
// machine it is shown in Finder or opened; elsewhere (another machine, a
// phone) a toast says so, with its path to copy.
func openFile(p *nui.Page, svc ui.Services, fp string, here bool) {
	full := fp
	if rest, ok := strings.CutPrefix(fp, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			full = filepath.Join(home, rest)
		}
	}
	copyPath := func() {
		svc.WriteClipboard(fp)
		p.App.Toast(nui.T("Copied"))
	}
	if !here {
		p.App.ToastAction(nui.T("{0} is not on this device", fp), nui.T("Copy path"), copyPath)
		return
	}
	if _, err := os.Stat(full); err != nil {
		p.App.ToastAction(nui.T("No such file: {0}", fp), nui.T("Copy path"), copyPath)
		return
	}
	reveal := nui.T("Show in folder")
	if p.App.Platform().OS == "darwin" {
		reveal = nui.T("Show in Finder")
	}
	p.App.ToastChoice(filepath.Base(full), reveal, func() {
		if r, ok := p.App.Backend().(nui.Revealer); ok {
			r.Reveal(full)
		} else {
			svc.OpenURL((&url.URL{Scheme: "file", Path: filepath.ToSlash(filepath.Dir(full))}).String())
		}
	}, nui.T("Open"), func() {
		svc.OpenURL((&url.URL{Scheme: "file", Path: filepath.ToSlash(full)}).String())
	})
}
