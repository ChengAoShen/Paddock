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

	"paddock/internal/hubserve"
	"paddock/internal/pairing"
)

const maxShareBytes = 2 << 20

// Shares are stored in a single file per Hub home. Serialize read-modify-write
// operations, including relay changes, across Hub instances in this process.
var shareMu sync.Mutex

type ShareRequest struct {
	TTLSeconds *int   `json:"ttl_seconds,omitempty"`
	Passcode   string `json:"passcode,omitempty"`
}

type Share struct {
	ID            string    `json:"id"`
	URL           string    `json:"url"`
	ExpiresAt     time.Time `json:"expires_at"`
	DeliverableID string    `json:"deliverable_id"`
}

func (h *Hub) CreateShare(ctx context.Context, id string, options ShareRequest) (Share, error) {
	if options.TTLSeconds != nil && (*options.TTLSeconds < 1 || *options.TTLSeconds > 30*86400) {
		return Share{}, badRequest(errors.New("ttl_seconds must be between 1 and 2592000"))
	}
	if len(options.Passcode) > 1024 {
		return Share{}, badRequest(errors.New("access code too long"))
	}
	d, err := h.db.Deliverable(id)
	if err != nil {
		return Share{}, notFound(err)
	}
	if len(d.Versions) == 0 || d.Versions[0].Hash == "" {
		return Share{}, notFound(errors.New("deliverable has no file"))
	}
	v := d.Versions[0]
	if v.Size > maxShareBytes || strings.HasPrefix(v.Hash, diskPrefix) {
		return Share{}, badRequest(errors.New("deliverable exceeds the 2 MiB share limit"))
	}
	// Read the registered version by content hash. The request's ID never
	// becomes a filesystem path.
	a, f, err := h.m.OpenAttachment(v.Hash)
	if err != nil {
		return Share{}, notFound(err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return Share{}, notFound(errors.New("deliverable file unavailable"))
	}
	body, err := io.ReadAll(io.LimitReader(f, maxShareBytes+1))
	if err != nil {
		return Share{}, err
	}
	if len(body) > maxShareBytes {
		return Share{}, badRequest(errors.New("deliverable exceeds the 2 MiB share limit"))
	}
	digest := sha256.Sum256(body)
	if hex.EncodeToString(digest[:]) != v.Hash {
		return Share{}, notFound(errors.New("deliverable file has changed"))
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
		ShareRequest
		Title       string `json:"title"`
		ContentType string `json:"content_type"`
		Body        []byte `json:"body_b64"`
	}{options, d.Title, mediaType, body}

	shareMu.Lock()
	defer shareMu.Unlock()
	list, err := h.readShares()
	if err != nil {
		return Share{}, err
	}
	base, err := h.shareRelay()
	if err != nil {
		return Share{}, err
	}
	var out Share
	if err := h.shareCall(ctx, http.MethodPost, base, "", payload, &out); err != nil {
		return Share{}, err
	}
	out.DeliverableID = id
	if err := h.writeShares(append(list, out)); err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		return Share{}, errors.Join(err, h.shareCall(cleanup, http.MethodDelete, base, out.ID, nil, nil))
	}
	return out, nil
}

func (h *Hub) ListShares() ([]Share, error) {
	shareMu.Lock()
	defer shareMu.Unlock()
	return h.readShares()
}

func (h *Hub) RevokeShare(ctx context.Context, id string) error {
	shareMu.Lock()
	defer shareMu.Unlock()
	list, err := h.readShares()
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
		if err := h.shareCall(ctx, http.MethodDelete, u.Scheme+"://"+u.Host, id, nil, nil); err != nil {
			return err
		}
		return h.writeShares(append(list[:i], list[i+1:]...))
	}
	return notFound(errors.New("share not found"))
}

func (h *Hub) readShares() ([]Share, error) {
	list := []Share{}
	b, err := os.ReadFile(filepath.Join(h.opts.Home, "shares.json"))
	if errors.Is(err, os.ErrNotExist) {
		return list, nil
	}
	if err != nil {
		return nil, err
	}
	return list, json.Unmarshal(b, &list)
}

func (h *Hub) writeShares(list []Share) error {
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

func (h *Hub) shareRelay() (string, error) {
	settings, err := hubserve.LoadSettings(h.opts.Home)
	if err != nil {
		return "", err
	}
	if settings.Relay == "" {
		return "", badRequest(errors.New("relay is disabled"))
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

func (h *Hub) shareCall(ctx context.Context, method, base, id string, body any, out *Share) error {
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

func (h *Hub) shareRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/deliverables/{id}/share", func(w http.ResponseWriter, r *http.Request) {
		var options ShareRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&options); err != nil && err != io.EOF {
			reply(w, nil, badRequest(errors.New("invalid share options")))
			return
		}
		s, err := h.CreateShare(r.Context(), r.PathValue("id"), options)
		if err != nil {
			reply(w, nil, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(s)
	})
	mux.HandleFunc("GET /v1/deliverables/shares", func(w http.ResponseWriter, r *http.Request) {
		list, err := h.ListShares()
		reply(w, list, err)
	})
	mux.HandleFunc("DELETE /v1/deliverables/shares/{shareId}", func(w http.ResponseWriter, r *http.Request) {
		if err := h.RevokeShare(r.Context(), r.PathValue("shareId")); err != nil {
			reply(w, nil, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
