package session

import (
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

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

// openFile answers a click on a file that is no deliverable: on this
// machine it is shown in Finder or opened; elsewhere (another machine, a
// phone) a toast says so, with its path to copy.
func openFile(p *nui.Page, c *ui.Context, fp string, here bool) {
	full := fp
	if rest, ok := strings.CutPrefix(fp, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			full = filepath.Join(home, rest)
		}
	}
	copyPath := func() {
		c.WriteClipboard(fp)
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
	open := func(path string) { c.OpenURL((&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()) }
	p.App.ToastChoice(filepath.Base(full), reveal, func() {
		if r, ok := p.App.Backend().(nui.Revealer); ok {
			r.Reveal(full)
		} else {
			open(filepath.Dir(full))
		}
	}, nui.T("Open"), func() { open(full) })
}

// followLink follows a link of the agent's text: a localhost link of a
// conversation that runs elsewhere asks first (forward.go); a page of the
// app, a deliverable the message names, a file; any other in the browser.
func (cv *convo) followLink(c *ui.Context, link string) {
	p := cv.p
	if host, port, ok := localTarget(link); ok {
		switch at := cv.runs(); {
		case at.ok:
			cv.askForward(c, link, at, host, port)
			return
		case at.needFull:
			p.App.ToastAction(nui.T("This address is on {0}. Opening it from here needs full permission on the Hub.", at.machine),
				nui.T("Open here anyway"), func() { openURL(c, link) })
			return
		}
	}
	if to, ok := pagePath(link); ok {
		p.Go(to)
		return
	}
	if d, ok := linkedDeliverable(cv.w(), cv.dir(), link); ok { // a deliverable the message names
		if d.Kind == "image" {
			cv.st.viewer.Show("dlv:" + d.ID)
		} else {
			p.Go("/deliverables/" + d.ID)
		}
		return
	}
	if fp := linkedFile(cv.dir(), link); fp != "" {
		openFile(p, c, fp, cv.filesHere())
		return
	}
	openURL(c, link)
}

func openURL(c *ui.Context, link string) {
	if ui.SafeToOpen(link) {
		c.OpenURL(link)
	}
}
