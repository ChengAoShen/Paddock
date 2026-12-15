package team

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"paddock/internal/acp"
	"paddock/internal/agentd"
	"paddock/internal/store"
)

// deliverablesSvc records, lists and serves deliverables for the Hub.
type deliverablesSvc struct {
	h *Hub

	// missing caches whether a file on the Hub's machine is gone, so a
	// list polled every few seconds does not stat every file each time.
	mu      sync.Mutex
	missing map[string]missingEntry
	now     func() time.Time
	stat    func(string) (os.FileInfo, error)
}

type missingEntry struct {
	missing bool
	checked time.Time
}

const (
	missingTTL = 30 * time.Second
	missingMax = 2048
)

func newDeliverablesSvc(h *Hub) *deliverablesSvc {
	return &deliverablesSvc{h: h, missing: map[string]missingEntry{}, now: time.Now, stat: os.Stat}
}

// autoKinds are the tool kinds whose paths are files the tool wrote:
// a read, search or fetch only names files, it never makes one.
var autoKinds = map[string]bool{"edit": true, "move": true, "execute": true}

// detect registers files a completed tool call wrote (pages, PDFs,
// images in the session's folder; see autoPick) and images in its
// output. Files read, and images a read returned, are never recorded.
func (s *deliverablesSvc) detect(row store.Session, b store.Block, images []acp.ContentBlock) {
	if autoKinds[b.Kind] && row.Dir != "" {
		for _, p := range b.Paths {
			if !filepath.IsAbs(p) {
				p = filepath.Join(row.Dir, p)
			}
			if !autoPick(row.Dir, p) {
				continue
			}
			if _, err := s.deliverFile(row, p, "", "auto"); err != nil {
				s.h.log.Debug("deliverable", "path", p, "err", err)
			}
		}
	}
	if b.Kind == "read" || b.Kind == "search" {
		return
	}
	for i, img := range images {
		a, err := s.saveB64(img.Data, img.MimeType)
		if err != nil {
			continue
		}
		title := b.Name
		if title == "" {
			title = "Screenshot"
		}
		s.deliver(store.Deliverable{Team: row.Team, Session: row.ID, URL: fmt.Sprintf("tool://%s/%s/%d", row.ID, b.ID, i), Title: title, Kind: "image"},
			store.Version{Hash: a.Hash, Mime: a.Mime, Size: a.Size, Source: "auto"})
	}
}

// DeliverFile stores a file's current content as a deliverable version.
func (h *Hub) DeliverFile(row store.Session, path, title, source string) (store.Deliverable, error) {
	return h.dlv.deliverFile(row, path, title, source)
}

// deliverFile stores a file's current content as a deliverable version.
func (s *deliverablesSvc) deliverFile(row store.Session, path, title, source string) (store.Deliverable, error) {
	if remote(row) {
		// The file is on the session's machine: fetched through its agentd.
		data, err := s.h.m.ReadFile(row.ID, path)
		if err != nil {
			return store.Deliverable{}, err
		}
		return s.deliverData(row, path, title, source, data)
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
		// Too big to keep a copy of (a video): recorded by its size and
		// time, and served from the file itself while it is there.
		v := store.Version{Hash: diskHash(fi), Mime: mimeOf(path, nil), Size: fi.Size(), Source: source}
		if source != "auto" {
			v.PresentedBy = row.ID
		}
		return s.deliver(store.Deliverable{Team: row.Team, Session: row.ID, Path: path, Title: title, Kind: kindOf(path)}, v), nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return store.Deliverable{}, err
	}
	return s.deliverData(row, path, title, source, data)
}

func (s *deliverablesSvc) deliverData(row store.Session, path, title, source string, data []byte) (store.Deliverable, error) {
	a, err := s.h.m.SaveAttachment(data, mimeOf(path, data))
	if err != nil {
		return store.Deliverable{}, err
	}
	_ = s.h.db.PutAttachment(store.Attachment{Hash: a.Hash, Mime: a.Mime, Size: a.Size})
	v := store.Version{Hash: a.Hash, Mime: a.Mime, Size: a.Size, Source: source}
	if source != "auto" {
		v.PresentedBy = row.ID
	}
	return s.deliver(store.Deliverable{Team: row.Team, Session: row.ID, Path: path, Title: title, Kind: kindOf(path)}, v), nil
}

// deliver records a deliverable version and announces new ones (and
// ones newly presented) to the team. Only presented ones go into the
// conversation: files a tool wrote stay on the Deliverables page.
func (s *deliverablesSvc) deliver(d store.Deliverable, v store.Version) store.Deliverable {
	out, added, err := s.h.db.AddDeliverable(d, v)
	if err != nil {
		s.h.log.Warn("deliverable", "err", err)
		return out
	}
	s.invalidateMissing(out.Path)
	if added {
		s.h.TeamEvent(out.Team, "deliverable", out)
		if out.Presented {
			s.h.m.Publish(out.Session, "deliverable", out)
		}
	}
	return out
}

func (s *deliverablesSvc) saveB64(data, mimeType string) (agentd.Attachment, error) {
	if data == "" {
		return agentd.Attachment{}, errors.New("no data")
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return agentd.Attachment{}, err
	}
	a, err := s.h.m.SaveAttachment(raw, mimeType)
	if err == nil {
		_ = s.h.db.PutAttachment(store.Attachment{Hash: a.Hash, Mime: a.Mime, Size: a.Size})
	}
	return a, err
}

// diskPrefix marks a version kept only as its file on disk (too big for
// a copy): "disk:<size>-<modification time>", so the same file written
// again unchanged is the same version.
const diskPrefix = "disk:"

func diskHash(fi os.FileInfo) string {
	return fmt.Sprintf("%s%d-%d", diskPrefix, fi.Size(), fi.ModTime().UnixNano())
}

// open opens a deliverable version's content for reading in place
// (version 0 means the latest): the Hub's copy, or for a file too big to
// copy, the file itself while it is unchanged. The caller closes it.
func (s *deliverablesSvc) open(id string, version int) (store.Version, *os.File, time.Time, error) {
	d, err := s.h.db.Deliverable(id)
	if err != nil {
		return store.Version{}, nil, time.Time{}, err
	}
	for _, v := range d.Versions {
		if (version != 0 && v.N != version) || v.Hash == "" {
			continue
		}
		if strings.HasPrefix(v.Hash, diskPrefix) {
			if d.Path == "" || remote(store.Session{Device: d.Device}) {
				return v, nil, time.Time{}, fmt.Errorf("deliverable %s: its file is on another machine", id)
			}
			f, err := os.Open(d.Path)
			if err != nil {
				return v, nil, time.Time{}, err
			}
			fi, err := f.Stat()
			if err == nil && diskHash(fi) != v.Hash {
				err = fmt.Errorf("%s has changed since version %d", d.Path, v.N)
			}
			if err != nil {
				f.Close()
				return v, nil, time.Time{}, err
			}
			if v.Mime == "" {
				v.Mime = mimeOf(d.Path, nil)
			}
			return v, f, fi.ModTime(), nil
		}
		a, f, err := s.h.m.OpenAttachment(v.Hash)
		if err != nil {
			return v, nil, time.Time{}, err
		}
		if v.Mime == "" {
			v.Mime = a.Mime
		}
		return v, f, v.Created, nil
	}
	return store.Version{}, nil, time.Time{}, fmt.Errorf("deliverable %s has no stored content for version %d", id, version)
}

// content returns a deliverable version's bytes (version 0 means the
// latest), up to MaxAttachment of them.
func (s *deliverablesSvc) content(id string, version int) (store.Version, []byte, error) {
	v, f, _, err := s.open(id, version)
	if err != nil {
		return v, nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, agentd.MaxAttachment))
	return v, data, err
}

func (s *deliverablesSvc) url(id string) string {
	base, err := s.h.baseURL()
	if err != nil {
		base = "http://" + agentd.DefaultListen
	}
	return base + "/v1/deliverables/" + id + "/content"
}

// list is the list's deliverables, each file on the Hub's machine that
// is no longer there marked missing (its versions' copies are still kept
// and shown).
func (s *deliverablesSvc) list(f store.DeliverableFilter) ([]store.Deliverable, error) {
	list, err := s.h.db.ListDeliverables(f)
	list = WithoutWorkingFiles(list)
	for i := range list {
		s.decorate(&list[i])
	}
	return list, err
}

// decorate is what a deliverable read from the store gets before it is
// returned: its kind from its extension for old plain files, and whether
// its file is gone.
func (s *deliverablesSvc) decorate(d *store.Deliverable) {
	reclassify(d)
	s.markMissing(d)
}

// markMissing marks a deliverable whose file, on the Hub's machine, is
// gone. Files on other machines are not looked at; what was looked at
// is remembered for missingTTL.
func (s *deliverablesSvc) markMissing(d *store.Deliverable) {
	if d.Path == "" || !filepath.IsAbs(d.Path) || remote(store.Session{Device: d.Device}) {
		return
	}
	now := s.now()
	s.mu.Lock()
	e, ok := s.missing[d.Path]
	s.mu.Unlock()
	if !ok || now.Sub(e.checked) >= missingTTL {
		_, err := s.stat(d.Path)
		e = missingEntry{missing: errors.Is(err, os.ErrNotExist), checked: now}
		s.mu.Lock()
		if len(s.missing) >= missingMax {
			clear(s.missing)
		}
		s.missing[d.Path] = e
		s.mu.Unlock()
	}
	if e.missing {
		d.Missing = true
	}
}

// invalidateMissing forgets what is known of a file, so the next look
// stats it again (it was just delivered, or edited).
func (s *deliverablesSvc) invalidateMissing(path string) {
	if path == "" {
		return
	}
	s.mu.Lock()
	delete(s.missing, path)
	s.mu.Unlock()
}

// DeliverableContent returns a deliverable version's bytes (version 0
// means the latest).
func (h *Hub) DeliverableContent(id string, version int) (store.Version, []byte, error) {
	return h.dlv.content(id, version)
}

// ListDeliverables lists deliverables (see deliverablesSvc.list).
func (h *Hub) ListDeliverables(f store.DeliverableFilter) ([]store.Deliverable, error) {
	return h.dlv.list(f)
}
