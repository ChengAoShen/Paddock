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

// imageDeliverable is the image deliverable a link of the text names, by
// its path as written (relative to where it was made, or whole).
func imageDeliverable(w *client.Workspace, link string) (string, bool) {
	if w == nil || !localImage(link) || strings.HasPrefix(link, "#") {
		return "", false
	}
	link = strings.TrimPrefix(link, "./")
	for _, d := range w.Deliverables {
		if d.Kind == "image" && d.Path != "" && (d.Path == link || strings.HasSuffix(d.Path, "/"+link)) {
			return d.ID, true
		}
	}
	return "", false
}
