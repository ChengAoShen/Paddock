package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"

	"paddock/internal/pairing"
)

// Updating the Hub from a device (service "hub"):
//
//	GET  /v1/update         the Hub's version, the latest release it can see, the agents an update stops (full)
//	POST /v1/update         update the Hub to the latest release, then it restarts (full)
//	GET  /v1/update/status  how the update goes, or how the last one went (full)
//
// The request names nothing: no URL, file or version beyond "latest". The
// Hub updates only from its own update feed, checked with the key compiled
// into it, and nothing comes from the device. One update at a time; each
// is logged with the device that asked.

// HubSelf is what the Hub says of itself (whoami).
type HubSelf struct {
	// Release is its Paddock release (0.0.6), "dev" for a build from
	// source; empty from a Hub older than 0.0.6.
	Release string `json:"release,omitempty"`
	// Build is what hosts it: "app" (the desktop app) or "cli" (`paddock
	// hub`).
	Build string `json:"build,omitempty"`
	OS    string `json:"os,omitempty"`
	Arch  string `json:"arch,omitempty"`
}

// Whoami is GET hub /v1/whoami: this device's record and the Hub.
type Whoami struct {
	Device *pairing.PairedDevice `json:"device"`
	Hub    WhoamiHub             `json:"hub"`
}

// WhoamiHub is the Hub as whoami tells it.
type WhoamiHub struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	HubSelf
	// RelayLimit: the relay said today that this Hub's room passed its
	// daily share of relayed messages (relay.HubLink.LimitReached).
	RelayLimit bool `json:"relay_limit,omitempty"`
}

// HubUpdater updates the Hub's own Paddock: the desktop app's updater, or
// the CLI's self-update (internal/selfupdate). It takes no source from
// anyone: it has its own.
type HubUpdater interface {
	// Check asks the update feed for the latest release.
	Check(ctx context.Context) (UpdateCheck, error)
	// Update installs the latest release and restarts the Hub, telling
	// progress each step. It returns once the restart is underway (the
	// Hub then goes away and comes back), or why it could not update: the
	// Hub then stays on its version.
	Update(ctx context.Context, progress func(UpdateStep)) error
}

// UpdateResults is a HubUpdater that knows how the last update went,
// across the restart (the CLI's, which rolls back a release that does not
// start).
type UpdateResults interface {
	LastUpdate() *UpdateResult
}

// UpdateCheck is what the update feed says.
type UpdateCheck struct {
	Current string `json:"current"`
	Latest  string `json:"latest,omitempty"`
	// Available: Latest is newer than Current.
	Available bool `json:"available"`
	// Manual, when set, is why this Hub cannot update itself and what
	// someone at the Hub does instead.
	Manual string `json:"manual,omitempty"`
}

// The steps of an update, in order.
const (
	StepChecking    = "checking"
	StepDownloading = "downloading"
	StepVerifying   = "verifying"
	StepInstalling  = "installing"
	StepRestarting  = "restarting"
)

// UpdateStep is how far an update is.
type UpdateStep struct {
	Step    string `json:"step"`
	Percent int    `json:"percent,omitempty"` // downloading
}

// UpdateResult is how an update ended.
type UpdateResult struct {
	From  string    `json:"from"`
	To    string    `json:"to"`
	OK    bool      `json:"ok"`
	Error string    `json:"error,omitempty"`
	At    time.Time `json:"at"`
	By    string    `json:"by,omitempty"` // the device that asked
}

// UpdateStatus is GET hub /v1/update/status.
type UpdateStatus struct {
	// State: idle, running, restarting (it went through; the Hub is
	// restarting) or failed.
	State string        `json:"state"`
	Step  *UpdateStep   `json:"step,omitempty"`
	From  string        `json:"from,omitempty"`
	To    string        `json:"to,omitempty"`
	By    string        `json:"by,omitempty"`
	Error string        `json:"error,omitempty"`
	Last  *UpdateResult `json:"last,omitempty"`
}

// UpdateInfo is GET hub /v1/update.
type UpdateInfo struct {
	UpdateCheck
	// CanUpdate: this Hub can update itself from here (no Manual).
	CanUpdate bool `json:"can_update"`
	// Running is how many agents run on the Hub's machine: an update
	// stops them (their conversations can be resumed).
	Running int          `json:"running"`
	Status  UpdateStatus `json:"status"`
	Error   string       `json:"error,omitempty"` // the feed could not be read
}

// UpdateRequest is POST hub /v1/update's body: nothing, or
// {"version": "latest"}. Anything else is refused.
type UpdateRequest struct {
	Version string `json:"version,omitempty"`
}

// updates is a Server's update state.
type updates struct {
	mu      sync.Mutex
	status  UpdateStatus
	checked time.Time
	check   UpdateCheck
	err     error
}

// updateCheckEvery is how long a check of the feed is reused.
const updateCheckEvery = time.Minute

func (s *Server) updateCheck(ctx context.Context, fresh bool) (UpdateCheck, error) {
	u := &s.upd
	u.mu.Lock()
	if !fresh && !u.checked.IsZero() && time.Since(u.checked) < updateCheckEvery {
		c, err := u.check, u.err
		u.mu.Unlock()
		return c, err
	}
	u.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	c, err := s.opts.Updater.Check(ctx)
	u.mu.Lock()
	u.check, u.err, u.checked = c, err, time.Now()
	u.mu.Unlock()
	return c, err
}

func (s *Server) updateStatus() UpdateStatus {
	s.upd.mu.Lock()
	st := s.upd.status
	s.upd.mu.Unlock()
	if st.State == "" {
		st.State = "idle"
	}
	if r, ok := s.opts.Updater.(UpdateResults); ok {
		st.Last = r.LastUpdate()
	}
	return st
}

// updateAPI adds the update routes to the Hub's API; full wraps a handler
// that needs full permission.
func (s *Server) updateAPI(m *http.ServeMux, full func(http.HandlerFunc) http.HandlerFunc) {
	// fullNow: full permission as the registry says now, not as the
	// session started.
	fullNow := func(h http.HandlerFunc) http.HandlerFunc {
		return full(func(w http.ResponseWriter, r *http.Request) {
			if d, _ := DeviceFrom(r); !s.livePerm(d).Allows(pairing.PermFull) {
				http.Error(w, "forbidden: updating the Hub needs full permission", http.StatusForbidden)
				return
			}
			if s.opts.Updater == nil {
				http.Error(w, "this Hub cannot update itself from here", http.StatusNotImplemented)
				return
			}
			h(w, r)
		})
	}
	m.HandleFunc("GET /v1/update", fullNow(func(w http.ResponseWriter, r *http.Request) {
		info := UpdateInfo{Status: s.updateStatus()}
		c, err := s.updateCheck(r.Context(), r.URL.Query().Get("fresh") == "1")
		info.UpdateCheck = c
		if err != nil {
			info.Error = err.Error()
		}
		info.CanUpdate = err == nil && c.Manual == ""
		if s.opts.Running != nil {
			rctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			info.Running, _ = s.opts.Running(rctx)
			cancel()
		}
		writeJSON(w, info)
	}))
	m.HandleFunc("GET /v1/update/status", fullNow(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, s.updateStatus())
	}))
	m.HandleFunc("POST /v1/update", fullNow(func(w http.ResponseWriter, r *http.Request) {
		d, _ := DeviceFrom(r)
		if err := readUpdateRequest(r.Body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		u := &s.upd
		u.mu.Lock()
		if u.status.State == "running" || u.status.State == "restarting" {
			u.mu.Unlock()
			http.Error(w, "an update of this Hub is already under way", http.StatusConflict)
			return
		}
		u.status = UpdateStatus{State: "running", Step: &UpdateStep{Step: StepChecking}, By: d.Name}
		u.mu.Unlock()
		fail := func(code int, msg string) {
			u.mu.Lock()
			u.status = UpdateStatus{State: "failed", Error: msg, By: d.Name, From: u.status.From, To: u.status.To}
			u.mu.Unlock()
			s.log.Warn("hub update refused or failed", "by", d.ID, "name", d.Name, "err", msg)
			if code != 0 {
				http.Error(w, msg, code)
			}
		}
		c, err := s.updateCheck(r.Context(), true)
		switch {
		case err != nil:
			fail(http.StatusBadGateway, "could not check for updates: "+err.Error())
			return
		case c.Manual != "":
			fail(http.StatusConflict, c.Manual)
			return
		case !c.Available:
			fail(http.StatusConflict, "this Hub already runs the latest release it can see ("+c.Current+")")
			return
		}
		u.mu.Lock()
		u.status.From, u.status.To = c.Current, c.Latest
		st := u.status
		u.mu.Unlock()
		s.log.Info("hub update requested by a device", "by", d.ID, "name", d.Name, "from", c.Current, "to", c.Latest)
		go func() {
			ctx := context.WithValue(context.Background(), updateByKey{}, d.Name)
			err := s.opts.Updater.Update(ctx, func(step UpdateStep) {
				u.mu.Lock()
				u.status.Step = &step
				u.mu.Unlock()
			})
			if err != nil {
				fail(0, err.Error())
				return
			}
			u.mu.Lock()
			u.status.State = "restarting"
			u.status.Step = &UpdateStep{Step: StepRestarting}
			u.mu.Unlock()
			s.log.Info("hub update installed; restarting", "by", d.ID, "name", d.Name, "to", c.Latest)
		}()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(st)
	}))
}

type updateByKey struct{}

// UpdateBy is the name of the device that asked for the update Update
// runs for.
func UpdateBy(ctx context.Context) string {
	s, _ := ctx.Value(updateByKey{}).(string)
	return s
}

// readUpdateRequest refuses a body that names anything but "latest".
func readUpdateRequest(body io.Reader) error {
	b, err := io.ReadAll(io.LimitReader(body, 1025))
	if err != nil {
		return err
	}
	if len(b) > 1024 {
		return errors.New("the request is too large")
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var req UpdateRequest
	if err := dec.Decode(&req); err != nil {
		return errors.New("an update names nothing but the version \"latest\": the Hub updates only from its own update feed")
	}
	if req.Version != "" && req.Version != "latest" {
		return errors.New("an update goes to the latest release only: the Hub chooses it from its own update feed")
	}
	return nil
}

// Whoami asks the Hub who this device is, and what the Hub is.
func (c *Client) Whoami(ctx context.Context) (Whoami, error) {
	var w Whoami
	err := c.Get(ctx, "http://hub/v1/whoami", &w)
	return w, err
}

// HubUpdate asks the Hub about updating itself (full permission). A Hub
// older than 0.0.6 answers ErrHubTooOld.
func (c *Client) HubUpdate(ctx context.Context, fresh bool) (UpdateInfo, error) {
	var out UpdateInfo
	u := "http://hub/v1/update"
	if fresh {
		u += "?fresh=1"
	}
	return out, c.manage(ctx, http.MethodGet, u, nil, &out)
}

// StartHubUpdate asks the Hub to update itself to the latest release.
func (c *Client) StartHubUpdate(ctx context.Context) (UpdateStatus, error) {
	var out UpdateStatus
	return out, c.manage(ctx, http.MethodPost, "http://hub/v1/update", UpdateRequest{Version: "latest"}, &out)
}

// HubUpdateStatus is how the Hub's update goes.
func (c *Client) HubUpdateStatus(ctx context.Context) (UpdateStatus, error) {
	var out UpdateStatus
	return out, c.manage(ctx, http.MethodGet, "http://hub/v1/update/status", nil, &out)
}
