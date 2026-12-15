package team

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"paddock/internal/pairing"
	"paddock/internal/relay"
)

// Publishing a deliverable gives one file of it a public link through the
// relay, with an expiry and an optional access code. The routes keep their
// first names (/v1/deliverables/{id}/share, /v1/deliverables/shares).

const maxPublishBytes = 2 << 20

// Publications are stored in a single file per Hub home. Serialize read-modify-write
// operations, including relay changes, across Hub instances in this process.
var publishMu sync.Mutex

// PublishRequest is how long the link lives and its access code.
type PublishRequest struct {
	TTLSeconds *int   `json:"ttl_seconds,omitempty"`
	Passcode   string `json:"passcode,omitempty"`
}

// Publication is a published deliverable: its public link.
type Publication struct {
	ID            string    `json:"id"`
	URL           string    `json:"url"`
	ExpiresAt     time.Time `json:"expires_at"`
	DeliverableID string    `json:"deliverable_id"`
}

func (h *Hub) Publish(ctx context.Context, id string, options PublishRequest) (Publication, error) {
	if options.TTLSeconds != nil && (*options.TTLSeconds < 1 || *options.TTLSeconds > 30*86400) {
		return Publication{}, BadRequest(errors.New("ttl_seconds must be between 1 and 2592000"))
	}
	if len(options.Passcode) > 1024 {
		return Publication{}, BadRequest(errors.New("access code too long"))
	}
	d, err := h.db.Deliverable(id)
	if err != nil {
		return Publication{}, NotFound(err)
	}
	if len(d.Versions) == 0 || d.Versions[0].Hash == "" {
		return Publication{}, NotFound(errors.New("deliverable has no file"))
	}
	v := d.Versions[0]
	if v.Size > maxPublishBytes || strings.HasPrefix(v.Hash, diskPrefix) {
		return Publication{}, BadRequest(errors.New("deliverable exceeds the 2 MiB share limit"))
	}
	// Read the registered version by content hash. The request's ID never
	// becomes a filesystem path.
	a, f, err := h.m.OpenAttachment(v.Hash)
	if err != nil {
		return Publication{}, NotFound(err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return Publication{}, NotFound(errors.New("deliverable file unavailable"))
	}
	body, err := io.ReadAll(io.LimitReader(f, maxPublishBytes+1))
	if err != nil {
		return Publication{}, err
	}
	if len(body) > maxPublishBytes {
		return Publication{}, BadRequest(errors.New("deliverable exceeds the 2 MiB share limit"))
	}
	digest := sha256.Sum256(body)
	if hex.EncodeToString(digest[:]) != v.Hash {
		return Publication{}, NotFound(errors.New("deliverable file has changed"))
	}
	contentType := v.Mime
	if contentType == "" {
		contentType = a.Mime
	}
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil || !strings.Contains(mediaType, "/") {
		mediaType = "application/octet-stream"
	}
	if charset := params["charset"]; charset != "" {
		mediaType = mime.FormatMediaType(mediaType, map[string]string{"charset": charset})
	}
	payload := struct {
		PublishRequest
		Title       string `json:"title"`
		ContentType string `json:"content_type"`
		Body        []byte `json:"body_b64"`
	}{options, d.Title, mediaType, body}

	publishMu.Lock()
	defer publishMu.Unlock()
	list, err := h.readPublications()
	if err != nil {
		return Publication{}, err
	}
	base, err := h.publishRelay()
	if err != nil {
		return Publication{}, err
	}
	var out Publication
	if err := h.publishCall(ctx, http.MethodPost, base, "", payload, &out); err != nil {
		return Publication{}, err
	}
	out.DeliverableID = id
	if err := h.writePublications(append(list, out)); err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		return Publication{}, errors.Join(err, h.publishCall(cleanup, http.MethodDelete, base, out.ID, nil, nil))
	}
	return out, nil
}

func (h *Hub) Publications() ([]Publication, error) {
	publishMu.Lock()
	defer publishMu.Unlock()
	return h.readPublications()
}

func (h *Hub) Unpublish(ctx context.Context, id string) error {
	publishMu.Lock()
	defer publishMu.Unlock()
	list, err := h.readPublications()
	if err != nil {
		return err
	}
	for i, s := range list {
		if s.ID != id {
			continue
		}
		// Revoke at the relay that issued the link, even after a relay move.
		u, err := url.Parse(s.URL)
		if err != nil {
			return err
		}
		if err := h.publishCall(ctx, http.MethodDelete, u.Scheme+"://"+u.Host, id, nil, nil); err != nil {
			return err
		}
		return h.writePublications(append(list[:i], list[i+1:]...))
	}
	return NotFound(errors.New("share not found"))
}

func (h *Hub) readPublications() ([]Publication, error) {
	list := []Publication{}
	b, err := os.ReadFile(filepath.Join(h.opts.Home, "shares.json"))
	if errors.Is(err, os.ErrNotExist) {
		return list, nil
	}
	if err != nil {
		return nil, err
	}
	return list, json.Unmarshal(b, &list)
}

func (h *Hub) writePublications(list []Publication) error {
	b, err := json.Marshal(list)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(h.opts.Home, ".shares-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(h.opts.Home, "shares.json"))
}

func (h *Hub) publishRelay() (string, error) {
	settings, err := relay.LoadSettings(h.opts.Home)
	if err != nil {
		return "", err
	}
	if settings.Relay == "" {
		return "", BadRequest(errors.New("relay is disabled"))
	}
	u, err := url.Parse(settings.Relay)
	if err != nil {
		return "", err
	}
	switch u.Scheme {
	case "ws":
		u.Scheme = "http"
	case "wss":
		u.Scheme = "https"
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return "", errors.New("invalid share relay URL")
	}
	return u.Scheme + "://" + u.Host, nil
}

func (h *Hub) publishCall(ctx context.Context, method, base, id string, body any, out *Publication) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	hub, err := pairing.LoadOrCreateHub(h.opts.Home)
	if err != nil {
		return err
	}
	endpoint := base + "/v1/shares/" + url.PathEscape(hub.ID())
	var data io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return err
		}
		data = bytes.NewReader(encoded)
	} else {
		endpoint += "/" + url.PathEscape(id)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, data)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+hub.IssueToken("hub", pairing.HubTokenTTL))
	req.Header.Set("Content-Type", "application/json")
	client := http.DefaultClient
	if h.opts.HTTP != nil {
		client = h.opts.HTTP
	}
	timeout := client.Timeout
	if timeout == 0 {
		timeout = 30 * time.Second
	}
	direct := &http.Client{Transport: client.Transport, Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	res, err := direct.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if method == http.MethodDelete && (res.StatusCode == http.StatusNoContent || res.StatusCode == http.StatusNotFound) {
		return nil
	}
	if method != http.MethodPost || res.StatusCode != http.StatusCreated {
		return fmt.Errorf("share relay returned HTTP %d", res.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 8192)).Decode(out); err != nil {
		return errors.New("invalid share relay response")
	}
	if len(out.ID) != 32 || strings.Trim(out.ID, "0123456789abcdef") != "" || out.ExpiresAt.IsZero() {
		return errors.New("invalid share relay response")
	}
	// Derive the public URL from the authenticated relay origin and ID.
	out.URL = base + "/s/" + out.ID
	return nil
}

func (h *Hub) publishRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/deliverables/{id}/share", func(w http.ResponseWriter, r *http.Request) {
		var options PublishRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&options); err != nil && err != io.EOF {
			Reply(w, nil, BadRequest(errors.New("invalid share options")))
			return
		}
		s, err := h.Publish(r.Context(), r.PathValue("id"), options)
		if err != nil {
			Reply(w, nil, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(s)
	})
	mux.HandleFunc("GET /v1/deliverables/shares", func(w http.ResponseWriter, r *http.Request) {
		list, err := h.Publications()
		Reply(w, list, err)
	})
	mux.HandleFunc("DELETE /v1/deliverables/shares/{shareId}", func(w http.ResponseWriter, r *http.Request) {
		if err := h.Unpublish(r.Context(), r.PathValue("shareId")); err != nil {
			Reply(w, nil, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
