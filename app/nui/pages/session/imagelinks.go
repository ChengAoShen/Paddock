package session

import (
	"regexp"
	"strings"

	"paddock/app/client"
)

// mdImage is a Markdown image: ![alt](destination "title").
var mdImage = regexp.MustCompile(`!\[([^\]\n]*)\]\(\s*([^)\s]+)(?:\s+"[^"\n]*")?\s*\)`)

// localImage reports whether a destination is a file path (not a URL).
func localImage(dest string) bool {
	l := strings.ToLower(dest)
	return dest != "" && !strings.Contains(dest, "://") && !strings.HasPrefix(l, "data:") && !strings.HasPrefix(dest, "//")
}

// linkLocalImages turns the Markdown images of an agent's text that name a
// file on the machine into links: the widget loads no images (it would show
// a bare "image"), and the picture itself comes under the message (a
// deliverable). A click opens it (followLink).
func linkLocalImages(text string) string {
	if !strings.Contains(text, "![") {
		return text
	}
	return mdImage.ReplaceAllStringFunc(text, func(m string) string {
		g := mdImage.FindStringSubmatch(m)
		if !localImage(g[2]) {
			return m
		}
		alt := strings.TrimSpace(g[1])
		if alt == "" {
			alt = g[2]
		}
		return "[" + alt + "](" + g[2] + ")"
	})
}

// linkedDeliverable is the deliverable a link of the text names, of any
// kind: by its path as written (relative to where it was made, or whole),
// or as a file:// link.
func linkedDeliverable(w *client.Workspace, dir, link string) (client.Deliverable, bool) {
	if w == nil {
		return client.Deliverable{}, false
	}
	fp := linkedFile(dir, link)
	if fp == "" && (!localImage(link) || strings.HasPrefix(link, "#")) {
		return client.Deliverable{}, false
	}
	if fp == "" {
		fp = link
	}
	rel := strings.TrimPrefix(strings.TrimPrefix(link, "file://"), "./")
	for _, d := range w.Deliverables {
		if d.Kind == "url" || d.Path == "" {
			continue
		}
		dp := strings.TrimPrefix(d.Path, "./")
		if dp == fp || dp == rel || strings.HasSuffix(dp, "/"+rel) || strings.HasSuffix(fp, "/"+dp) {
			return d, true
		}
	}
	return client.Deliverable{}, false
}
