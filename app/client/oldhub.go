package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"paddock/internal/agents"
)

// Old Hubs: every way this app reads a Hub older than itself is here, and
// nowhere else.
//
// MinHubRelease is the oldest Hub this app reads. An older one is still
// read as far as it answers, but the workspace says it needs updating
// (hubTooOldNotice), and nothing here is kept for it. What the supported
// Hubs older than this app lack, and what the app does instead:
//
//	before 0.0.20  no GET /v1/snapshot (it answers 404): the agents' and
//	               tasks' states are worked out here from the Hub's lists,
//	               with internal/agents' rules (DeriveStates)
//	before 0.0.22  no Needs-You queue in the snapshot: it is read from
//	               GET /v1/attention, and which items need the person is
//	               told by their kind (readAttention)
//	before 0.0.22  no assignee on approvals: the queue lists the person's
//	               own only, as an approval without one is (ForAgent)
//	before 0.0.22  no POST /v1/bundle: reads go one by one (bundle.go
//	               asks missingRoute)
//	before 0.0.22  no folded stream (GET /v1/sessions/{id}/items, 404): the
//	               app follows the raw events and folds them itself with
//	               the Hub's own fold, internal/convfold (followRaw), and
//	               replays them for the items a window let go
//	               (replayBefore); Live.rawEvents says so
//	before 0.0.21  no 我的时区: GET /v1/settings/timezone answers 404 and
//	               the zone is "" (zone.go)
//	any release    a route a Hub does not have (404 or 405 with no JSON
//	               error) is ErrOldHub to the pages (oldHub, doNew)
//
// The sample workspace plays a Hub that has no snapshot, so it fills its
// states with DeriveStates too.
const MinHubRelease = "0.0.16"

// ErrOldHub is returned for what a newer Hub can do and this one cannot
// yet: its Paddock is older than this app's.
var ErrOldHub = errors.New("this Hub's Paddock is older than this app and cannot do this yet: update Paddock on the Hub")

// OldHubError is ErrOldHub about one thing the Hub cannot do (What: one
// of the OldHub constants), so a page can say what to do instead; it is
// ErrOldHub to errors.Is. ErrOldHub is the one "Hub too old" error.
type OldHubError struct{ What string }

// What an old Hub cannot do.
const (
	OldHubPairing = "pairing" // make a pairing code or manage its devices for this computer
	OldHubCatalog = "catalog" // serve the catalog of skills and MCP servers
)

// OldHub is the OldHubError about what.
func OldHub(what string) error { return &OldHubError{What: what} }

func (e *OldHubError) Error() string {
	switch e.What {
	case OldHubPairing:
		return "this Hub's Paddock is too old to pair from here: pair on the Hub itself or update it"
	case OldHubCatalog:
		return "this Hub has no catalog: it needs updating"
	}
	return ErrOldHub.Error()
}

func (e *OldHubError) Is(target error) bool { return target == ErrOldHub }

// OldHubAbout is what an old Hub could not do when err is about one
// thing ("" otherwise).
func OldHubAbout(err error) string {
	var o *OldHubError
	if errors.As(err, &o) {
		return o.What
	}
	return ""
}

// missingRoute: the Hub answered as one without the route does (its mux's
// 404, or 405 for a path it has with other methods).
func missingRoute(code int) bool {
	return code == http.StatusNotFound || code == http.StatusMethodNotAllowed
}

// oldHub is err, or ErrOldHub when the Hub has no such route.
func oldHub(err error) error {
	if err != nil && (strings.Contains(err.Error(), "405") || strings.Contains(err.Error(), "404 Not Found")) {
		return ErrOldHub
	}
	return err
}

// doNew is do for an endpoint that newer Hubs have: a Hub without it
// answers 404 with no JSON error, which is ErrOldHub.
func (a *Agentd) doNew(ctx context.Context, method, path string, body, out any) error {
	code, b, err := a.raw(ctx, method, path, body)
	if err != nil {
		return err
	}
	if code >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			return fmt.Errorf("agentd: %s", e.Error)
		}
		if missingRoute(code) {
			return ErrOldHub
		}
		return fmt.Errorf("agentd: %s %s: %s", method, path, http.StatusText(code))
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(b, out)
}

// hubTooOldNotice is the workspace's notice for a Hub older than
// MinHubRelease ("" for any other, and one that does not say).
func hubTooOldNotice(name, release string) string {
	if release == "" || IsDevVersion(release) {
		return ""
	}
	if c, ok := CompareVersions(release, MinHubRelease); !ok || c >= 0 {
		return ""
	}
	if Lang() == "zh" {
		return name + " 上的 Paddock 是 " + release + "，比这个 App 支持的最旧版本 " + MinHubRelease + " 还旧，有些内容可能显示不对。请在 " + name + " 上更新 Paddock。"
	}
	return name + " runs Paddock " + release + ", older than " + MinHubRelease + ", the oldest this app supports: some of it may show wrong. Update Paddock on " + name + "."
}

// ── before 0.0.20: no snapshot ──────────────────────────────

// errNoSnapshot: the Hub is older than /v1/snapshot (it answers 404).
var errNoSnapshot = errors.New("agentd: no /v1/snapshot")

// snapRetry is how long a Hub that said it has no snapshot is not asked
// again (it may be updated meanwhile).
const snapRetry = 10 * time.Minute

// DeriveStates fills a workspace's states and counts the way the Hub's
// snapshot does, with the same internal/agents rules, from the workspace's
// own fields: for a Hub without a snapshot (before 0.0.20) and for the
// sample workspace, which plays a Hub. Nothing else in the App derives a
// state.
func DeriveStates(w *Workspace) {
	pending := map[string]int{}
	for _, p := range w.Approvals {
		pending[p.SessionID]++
	}
	for i := range w.Agents {
		derive(&w.Agents[i], pending[w.Agents[i].ID])
	}
	for i := range w.EndedSubs {
		derive(&w.EndedSubs[i], pending[w.EndedSubs[i].ID])
	}
	byTask := map[string][]agents.Agent{}
	for _, a := range w.Agents {
		if a.Planned || a.Draft || a.BgTask != "" {
			continue // as CountsOf
		}
		byTask[a.TaskID] = append(byTask[a.TaskID], asAgent(a))
	}
	for i := range w.Tasks {
		t := &w.Tasks[i]
		t.State = agents.TaskState(byTask[t.ID], !t.Accepted.IsZero(), taskDone(w, *t))
		t.Status, t.Progress = statusOf(t.State), progressOf(t.State)
	}
	w.Counts = CountsOf(w.Agents)
}

// derive fills an agent's State, Waiting and Background from its own
// fields with internal/agents.
func derive(a *Agent, approvals int) {
	in := signalsOf(*a, approvals)
	a.State, a.Waiting = agents.StateOf(in), agents.ItemsOf(in)
	a.Background = a.State == agents.Idle && agents.BackgroundOf(in) > 0
}

// taskDone is TaskState's done: its team's status is done (the Hub's
// rule), or its lead reported done; a solo conversation idle after a turn
// (agents.SoloDone).
func taskDone(w *Workspace, t Task) bool {
	if t.teamDone {
		return true // the team's status, as the Hub reads it
	}
	for _, a := range w.Agents {
		if a.ID != t.Lead {
			continue
		}
		if t.Template == "solo" && a.TaskID == a.ID {
			return agents.SoloDone(signalsOf(a, 0))
		}
		return a.ReportStatus == agents.ReportDone
	}
	return false
}

// signalsOf is what agents.StateOf reads, from an agent's own fields.
func signalsOf(a Agent, approvals int) agents.Signals {
	raw := string(a.Status)
	if a.Status == StatusQueued {
		raw = agents.ProcStarting // about to start: busy, as starting is
	}
	in := agents.Signals{Process: raw, Approvals: approvals, Report: a.ReportStatus,
		HandedOff: a.Role == RoleHistory || a.HandedTo != "", Turns: a.Turns}
	switch {
	case a.Role == RoleSubagent:
		in.Sub, in.SubStatus = true, raw // by its tool result or task state
	case a.Status == StatusDone:
		// no program status: a member whose turn is over (the sample's
		// word). Its program still runs, as an idle one's does.
		in.Process = agents.ProcIdle
	}
	if a.Outage != nil {
		in.Outage, in.OutageRunning = true, a.Outage.Running
	}
	if a.Background {
		in.Background = 1
	}
	return in
}

// ── before 0.0.22: the Needs-You queue apart ─────────────────

// attentionApart: the Needs-You queue is read on its own, the Hub's last
// snapshot not carrying it (none read yet, or one older than version 2).
func (l *Live) attentionApart() bool { return !l.lastSnapshot().hasAttention() }

// readAttention reads GET /v1/attention, the Needs-You queue of a Hub
// whose snapshot does not carry it (0.0.16 to 0.0.21). Which items need
// the person is told by their kind, as the Hub does now.
func (a *Agentd) readAttention(ctx context.Context) ([]AttentionItem, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(a.Base, "/")+"/v1/attention", nil)
	if err != nil {
		return nil, err
	}
	res, err := httpClient(a.HTTP).Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("attention: %s", res.Status)
	}
	var out []AttentionItem
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&out); err != nil {
		return nil, err
	}
	if out == nil {
		out = []AttentionItem{}
	}
	MarkNeedsYou(out)
	return out, nil
}

// MarkNeedsYou says of each item whether it needs the person, by its kind
// (agents.NeedsYouKind), as the Hub does: for a Hub that does not say
// (before 0.0.22) and the sample's queue.
func MarkNeedsYou(items []AttentionItem) {
	for i := range items {
		items[i].NeedsPerson = agents.NeedsYouKind(string(items[i].Kind))
	}
}
