package team

import (
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"strings"

	"paddock/internal/acp"
	"paddock/internal/agentd"
	"paddock/internal/store"
)

// deliverableKinds maps file extensions Paddock picks up by itself to
// deliverable kinds.
var deliverableKinds = map[string]string{
	".png": "image", ".jpg": "image", ".jpeg": "image", ".gif": "image", ".webp": "image", ".svg": "image",
	".pdf": "pdf", ".html": "html", ".htm": "html", ".md": "markdown",
}

func kindOf(path string) string {
	if k, ok := deliverableKinds[strings.ToLower(filepath.Ext(path))]; ok {
		return k
	}
	return "file"
}

func mimeOf(path string, data []byte) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".markdown":
		return "text/markdown"
	case ".svg":
		return "image/svg+xml"
	}
	if t := mime.TypeByExtension(strings.ToLower(filepath.Ext(path))); t != "" {
		if i := strings.IndexByte(t, ';'); i >= 0 {
			t = t[:i]
		}
		return t
	}
	return ""
}

// noiseDirs are folders whose files are never picked up by themselves:
// dependencies, caches and build output (presenting one still works).
var noiseDirs = map[string]bool{
	"node_modules": true, "vendor": true, "dist": true, "build": true, "target": true,
	"__pycache__": true, "venv": true,
}

// noise reports whether a file a tool wrote sits in a dependency, cache,
// build or hidden folder (or is hidden itself), judged by its path inside
// the session's folder (by the whole path when outside it).
func noise(dir, p string) bool {
	rel := p
	if dir != "" {
		if r, err := filepath.Rel(dir, p); err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)) {
			rel = r
		}
	}
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if noiseDirs[part] || (strings.HasPrefix(part, ".") && part != "." && part != "..") {
			return true
		}
	}
	return false
}

// detectDeliverables registers files a completed tool call produced
// (screenshots, pages, PDFs, reports, images) and images in its output.
func (h *Hub) detectDeliverables(row store.Session, b store.Block, images []acp.ContentBlock) {
	for _, p := range b.Paths {
		if _, ok := deliverableKinds[strings.ToLower(filepath.Ext(p))]; !ok {
			continue
		}
		if !filepath.IsAbs(p) && row.Dir != "" {
			p = filepath.Join(row.Dir, p)
		}
		if noise(row.Dir, p) {
			continue
		}
		if _, err := h.deliverFile(row, p, "", "auto"); err != nil {
			h.log.Debug("deliverable", "path", p, "err", err)
		}
	}
	for i, img := range images {
		a, err := h.saveB64(img.Data, img.MimeType)
		if err != nil {
			continue
		}
		title := b.Name
		if title == "" {
			title = "Screenshot"
		}
		h.deliver(store.Deliverable{Team: row.Team, Session: row.ID, URL: fmt.Sprintf("tool://%s/%s/%d", row.ID, b.ID, i), Title: title, Kind: "image"},
			store.Version{Hash: a.Hash, Mime: a.Mime, Size: a.Size, Source: "auto"})
	}
}

// deliverFile stores a file's current content as a deliverable version.
func (h *Hub) deliverFile(row store.Session, path, title, source string) (store.Deliverable, error) {
	if remote(row) {
		// The file is on the session's machine: fetched through its agentd.
		data, err := h.m.ReadFile(row.ID, path)
		if err != nil {
			return store.Deliverable{}, err
		}
		return h.deliverData(row, path, title, source, data)
	}
	fi, err := os.Stat(path)
	if err != nil {
		return store.Deliverable{}, err
	}
	// One key per file however it was named (present resolves links, a
	// tool call's path may not: /tmp and /private/tmp on macOS).
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	if fi.IsDir() {
		return store.Deliverable{}, fmt.Errorf("%s is a directory", path)
	}
	if fi.Size() > agentd.MaxAttachment {
		return store.Deliverable{}, fmt.Errorf("%s is too large (%d bytes)", path, fi.Size())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return store.Deliverable{}, err
	}
	return h.deliverData(row, path, title, source, data)
}

func (h *Hub) deliverData(row store.Session, path, title, source string, data []byte) (store.Deliverable, error) {
	a, err := h.m.SaveAttachment(data, mimeOf(path, data))
	if err != nil {
		return store.Deliverable{}, err
	}
	_ = h.db.PutAttachment(store.Attachment{Hash: a.Hash, Mime: a.Mime, Size: a.Size})
	v := store.Version{Hash: a.Hash, Mime: a.Mime, Size: a.Size, Source: source}
	if source != "auto" {
		v.PresentedBy = row.ID
	}
	return h.deliver(store.Deliverable{Team: row.Team, Session: row.ID, Path: path, Title: title, Kind: kindOf(path)}, v), nil
}

// remote reports whether a session runs on another machine (a node).
func remote(x store.Session) bool { return x.Device != "" && x.Device != "local" }

// readSessionFile reads a file in a session's working directory, through
// agentd when the session runs on another machine.
func (h *Hub) readSessionFile(x store.Session, p string) (string, []byte, error) {
	if remote(x) {
		data, err := h.m.ReadFile(x.ID, p)
		if err != nil {
			return "", nil, fmt.Errorf("%s: %w", p, err)
		}
		return p, data, nil
	}
	full, err := acp.Confine(x.Dir, p)
	if err != nil {
		return "", nil, fmt.Errorf("%s: %w", p, err)
	}
	data, err := os.ReadFile(full)
	return full, data, err
}

// deliver records a deliverable version and announces new ones (and
// ones newly presented).
func (h *Hub) deliver(d store.Deliverable, v store.Version) store.Deliverable {
	out, added, err := h.db.AddDeliverable(d, v)
	if err != nil {
		h.log.Warn("deliverable", "err", err)
		return out
	}
	if added {
		h.teamEvent(out.Team, "deliverable", out)
		h.m.Publish(out.Session, "deliverable", out)
	}
	return out
}

func (h *Hub) saveB64(data, mimeType string) (agentd.Attachment, error) {
	if data == "" {
		return agentd.Attachment{}, errors.New("no data")
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return agentd.Attachment{}, err
	}
	a, err := h.m.SaveAttachment(raw, mimeType)
	if err == nil {
		_ = h.db.PutAttachment(store.Attachment{Hash: a.Hash, Mime: a.Mime, Size: a.Size})
	}
	return a, err
}

// DeliverableContent returns a deliverable version's bytes (version 0
// means the latest).
func (h *Hub) DeliverableContent(id string, version int) (store.Version, []byte, error) {
	d, err := h.db.Deliverable(id)
	if err != nil {
		return store.Version{}, nil, err
	}
	for _, v := range d.Versions {
		if (version == 0 || v.N == version) && v.Hash != "" {
			a, data, err := h.m.Attachment(v.Hash)
			if err != nil {
				return v, nil, err
			}
			if v.Mime == "" {
				v.Mime = a.Mime
			}
			return v, data, nil
		}
	}
	return store.Version{}, nil, fmt.Errorf("deliverable %s has no stored content for version %d", id, version)
}

func (h *Hub) deliverableURL(id string) string {
	base, err := h.baseURL()
	if err != nil {
		base = "http://" + agentd.DefaultListen
	}
	return base + "/v1/deliverables/" + id + "/content"
}

// ListDeliverables is the list's deliverables, each file on the Hub's
// machine that is no longer there marked missing (its versions' copies
// are still kept and shown).
func (h *Hub) ListDeliverables(f store.DeliverableFilter) ([]store.Deliverable, error) {
	list, err := h.db.ListDeliverables(f)
	for i := range list {
		h.markMissing(&list[i])
	}
	return list, err
}

// markMissing marks a deliverable whose file, on the Hub's machine, is
// gone. Files on other machines are not looked at.
func (h *Hub) markMissing(d *store.Deliverable) {
	if d.Path == "" || !filepath.IsAbs(d.Path) || (d.Device != "" && d.Device != "local") {
		return
	}
	if _, err := os.Stat(d.Path); errors.Is(err, os.ErrNotExist) {
		d.Missing = true
	}
}
