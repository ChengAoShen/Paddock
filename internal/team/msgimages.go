package team

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"paddock/internal/acp"
	"paddock/internal/store"
)

const (
	maxMessageImages = 6        // images picked up from one message
	maxMessageImage  = 20 << 20 // bytes of one such image
)

// imagePath matches a token that ends in an image extension: it finds the
// destination of a markdown image or link, a `code span` and a bare path
// alike, as they are all one run of path characters.
var imagePath = regexp.MustCompile("(?i)[^\\s\"'()<>\\[\\]`,;]+\\.(?:png|jpe?g|gif|webp|svg)\\b")

// messageImagePaths are the image files a message's text names, as written
// (at most maxMessageImages, each once). URLs and data: URIs are skipped:
// nothing is ever fetched from the network because a message says so.
func messageImagePaths(text string) []string {
	var out []string
	for _, loc := range imagePath.FindAllStringIndex(text, -1) {
		p := text[loc[0]:loc[1]]
		l := strings.ToLower(p)
		if i := strings.LastIndexAny(text[:loc[0]], " \t\r\n("); strings.HasPrefix(strings.ToLower(text[i+1:]), "data:") {
			continue // the tail of a data: URI
		}
		if strings.Contains(p, "://") || strings.HasPrefix(l, "data:") || strings.HasPrefix(p, "//") || strings.HasPrefix(p, "~") {
			continue
		}
		if addUnique2(&out, p) && len(out) == maxMessageImages {
			break
		}
	}
	return out
}

func addUnique2(xs *[]string, s string) bool {
	for _, x := range *xs {
		if x == s {
			return false
		}
	}
	*xs = append(*xs, s)
	return true
}

// workspaceImage is the path of an image file a message named when it is a
// regular file of at most maxMessageImage bytes inside the session's
// directory or worktree (a relative path is tried in the worktree first), symlinks resolved (so a link out of it is
// refused); "" otherwise. The path returned is the one a tool call would
// have given (not symlink-resolved), so both register the same file.
func workspaceImage(row store.Session, p string) string {
	var roots []string
	for _, r := range []string{row.Worktree, row.Dir} {
		if r != "" {
			roots = append(roots, r)
		}
	}
	for _, root := range roots {
		full, err := acp.Confine(root, p)
		if err != nil {
			continue
		}
		fi, err := os.Stat(full)
		if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxMessageImage {
			continue
		}
		if filepath.IsAbs(p) {
			return filepath.Clean(p)
		}
		return filepath.Join(root, p)
	}
	return ""
}

// deliverMessageImages registers the images an agent's message names as
// deliverables of the session (source "message") and announces each after
// the message, even one already registered unchanged by a tool call (no
// new version then): the picture is shown where the message is.
func (h *Hub) deliverMessageImages(row store.Session, m store.Message) {
	var text string
	for i := len(m.Content) - 1; i >= 0; i-- { // the last of what it said
		if m.Content[i].Type == "text" && strings.TrimSpace(m.Content[i].Text) != "" {
			text = m.Content[i].Text
			break
		}
	}
	for _, p := range messageImagePaths(text) {
		if remote(row) {
			// The file is on another machine: agentd there reads it, confined.
			if !filepath.IsAbs(p) && row.Dir != "" {
				p = filepath.Join(row.Dir, p)
			}
		} else if p = workspaceImage(row, p); p == "" {
			continue
		}
		d, err := h.dlv.deliverFile(row, p, "", "message")
		if err != nil {
			h.log.Debug("message image", "path", p, "err", err)
			continue
		}
		h.m.Publish(row.ID, "deliverable", d)
	}
}
