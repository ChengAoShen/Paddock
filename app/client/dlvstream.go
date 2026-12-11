package client

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Deliverables too big to read whole (a video) are streamed: a player
// asks for ranges of one, a save copies it to a file as it arrives.

// FileStreamer is a Source that streams a deliverable's content ("dlv:<id>")
// instead of reading it whole: rng is a Range header ("" for all of it).
// The caller closes the response's body.
type FileStreamer interface {
	StreamFile(ctx context.Context, ref, rng string) (*http.Response, error)
}

// DeliverableStream asks the Hub for a deliverable's latest (version 0) or
// given version's content, a range of it when rng is a Range header. The
// response is 200 or 206; the caller closes its body.
func (a *Agentd) DeliverableStream(ctx context.Context, id string, version int, rng string) (*http.Response, error) {
	p := "/v1/deliverables/" + url.PathEscape(id) + "/content"
	if version > 0 {
		p += "?version=" + strconv.Itoa(version)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.url(p), nil)
	if err != nil {
		return nil, err
	}
	if rng != "" {
		req.Header.Set("Range", rng)
	}
	res, err := httpClient(a.HTTP).Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusPartialContent {
		res.Body.Close()
		return nil, fmt.Errorf("agentd: deliverable: %s", res.Status)
	}
	return res, nil
}

// StreamFile streams a deliverable's content from the Hub.
func (l *Live) StreamFile(ctx context.Context, ref, rng string) (*http.Response, error) {
	id, ok := strings.CutPrefix(ref, "dlv:")
	if !ok {
		return nil, ErrUnsupported
	}
	return l.agentd.DeliverableStream(ctx, id, 0, rng)
}

// FetchToTemp writes a deliverable's content to a file of its own under
// this device's temporary folder, as it arrives (streamed when the
// source can, else read whole), and returns its path. The file is named
// name so the system's apps know what it is.
func FetchToTemp(ctx context.Context, s Source, ref, key, name string) (string, error) {
	dir := filepath.Join(os.TempDir(), "paddock-deliverables", safeName(key))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	to := filepath.Join(dir, safeName(name))
	tmp, err := os.CreateTemp(dir, ".part-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if fs, ok := s.(FileStreamer); ok {
		res, err := fs.StreamFile(ctx, ref, "")
		if err == nil {
			_, err = io.Copy(tmp, res.Body)
			res.Body.Close()
		}
		if err != nil {
			tmp.Close()
			return "", err
		}
	} else {
		_, b, err := s.File(ctx, ref)
		if err == nil {
			_, err = tmp.Write(b)
		}
		if err != nil {
			tmp.Close()
			return "", err
		}
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	return to, os.Rename(tmp.Name(), to)
}

func safeName(s string) string {
	s = filepath.Base(strings.NewReplacer("/", "-", "\\", "-", ":", "-").Replace(s))
	if s == "." || s == "" || s == ".." {
		return "file"
	}
	return s
}

// mediaExt are the extensions of audio and video files: older Hubs
// recorded them as plain files.
var mediaExt = map[string]string{
	".mp4": "video", ".mov": "video", ".m4v": "video", ".webm": "video",
	".mp3": "audio", ".m4a": "audio", ".wav": "audio",
}
