package agentd

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"paddock/internal/worktree"
)

// SaveAttachment stores an uploaded file.
func (m *Manager) SaveAttachment(data []byte, mimeType string) (Attachment, error) {
	a, err := m.att.Save(data, mimeType)
	a.Path = ""
	return a, err
}

// Attachment returns a stored file.
func (m *Manager) Attachment(hash string) (Attachment, []byte, error) {
	return m.att.Get(hash)
}

// OpenAttachment opens a stored attachment's file (the caller closes it).
func (m *Manager) OpenAttachment(hash string) (Attachment, *os.File, error) {
	return m.att.Open(hash)
}

// saveUpload writes an uploaded file under .paddock/attachments in dir,
// with its own name (numbered when taken), and returns its path relative
// to dir.
func saveUpload(dir string, u FileUpload) (string, error) {
	data, err := base64.StdEncoding.DecodeString(u.Data)
	if err != nil {
		return "", err
	}
	if len(data) > maxUpload {
		return "", fmt.Errorf("larger than %d MB", maxUpload>>20)
	}
	name := filepath.Base(filepath.Clean("/" + u.Name))
	if name == "/" || name == "." || strings.HasPrefix(name, ".") {
		name = "file" + name
	}
	att := filepath.Join(worktree.DirName, "attachments")
	if err := os.MkdirAll(filepath.Join(dir, att), 0o755); err != nil {
		return "", err
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 1; ; i++ {
		rel := filepath.Join(att, name)
		f, err := os.OpenFile(filepath.Join(dir, rel), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if os.IsExist(err) {
			name = fmt.Sprintf("%s-%d%s", base, i+1, ext)
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.Write(data)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return rel, err
	}
}

// serveAttachment sends a stored file as it is on disk, without reading
// it whole. ?side=N asks for an image no larger than N pixels on either
// edge (a thumbnail; Attachments.Scaled); a Hub before 0.0.23 ignores it
// and sends the original, which the app scales itself. A file named by
// its content never changes: the app may keep it for good.
func (m *Manager) serveAttachment(w http.ResponseWriter, r *http.Request) {
	hash := r.PathValue("hash")
	a, f, err := m.att.Open(hash)
	if side, _ := strconv.Atoi(r.URL.Query().Get("side")); err == nil && side > 0 {
		f.Close()
		if a, err = m.att.Scaled(hash, side); err == nil {
			f, err = os.Open(a.Path)
		}
	}
	if err != nil {
		reply(w, nil, notFound(err))
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		reply(w, nil, notFound(err))
		return
	}
	if a.Mime != "" {
		w.Header().Set("Content-Type", a.Mime)
	}
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	w.Header().Set("ETag", `"`+filepath.Base(a.Path)+`"`)
	http.ServeContent(w, r, "", fi.ModTime(), f)
}
