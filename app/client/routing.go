package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// The routing setup beyond the tiers: groups made, changed and removed,
// the dry run, the flow of requests, and the setup's export and import
// (internal/gateway groups.go, flow.go).

// Flow mirrors GET /paddock/flow: the requests of each window ("5m",
// "1h", "today") counted by the path they took.
type Flow struct {
	Now     time.Time             `json:"now"`
	Windows map[string][]FlowEdge `json:"windows"`
}

// FlowEdge is the requests that took one path in a window
// (gateway.FlowEdge).
type FlowEdge struct {
	Session      string    `json:"session,omitempty"`
	AgentSession string    `json:"agent_session,omitempty"`
	Model        string    `json:"model"`
	Group        string    `json:"group,omitempty"`
	Tier         string    `json:"tier,omitempty"`
	Provider     string    `json:"provider,omitempty"`
	Upstream     string    `json:"upstream,omitempty"`
	AccountID    string    `json:"account_id,omitempty"`
	Account      string    `json:"account,omitempty"`
	Own          bool      `json:"own,omitempty"`
	Refused      bool      `json:"refused,omitempty"`
	Status       int       `json:"status,omitempty"`
	Reason       string    `json:"reason,omitempty"`
	Requests     int       `json:"requests"`
	Errors       int       `json:"errors,omitempty"`
	InputTokens  int64     `json:"input_tokens,omitempty"`
	OutputTokens int64     `json:"output_tokens,omitempty"`
	CostUSD      float64   `json:"cost_usd,omitempty"`
	Last         time.Time `json:"last"`
}

// Flow fetches the flow; nil from a gateway that does not count it.
func (g *Gateway) Flow(ctx context.Context) *Flow {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(g.Base, "/")+"/paddock/flow", nil)
	if err != nil {
		return nil
	}
	res, err := httpClient(g.HTTP).Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	var f Flow
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&f) != nil {
		return nil
	}
	return &f
}

// InUse is a group delete refused: the group is named by UsedBy.
type InUse struct{ UsedBy []string }

func (e *InUse) Error() string { return "in use by " + strings.Join(e.UsedBy, ", ") }

// TryShapes are the dry run's sample requests: short question, long
// prompt with high effort, a tool-heavy turn.
var TryShapes = []string{"short", "heavy", "tools"}

// TryResult is gateway.TryResult.
type TryResult struct {
	Model      string    `json:"model"`
	Tier       string    `json:"tier,omitempty"`
	TierReason string    `json:"tier_reason,omitempty"`
	RoutedAs   string    `json:"routed_as"`
	Strategy   string    `json:"strategy"`
	Seats      []TrySeat `json:"seats"`
	Skipped    []TrySeat `json:"skipped,omitempty"`
	Decision   string    `json:"decision,omitempty"`
	// NoSticky: the dry run ignores which account a conversation is on.
	NoSticky bool   `json:"no_sticky,omitempty"`
	Nothing  string `json:"nothing,omitempty"`
	// Role is who it asked as; Defaulted the role whose default group
	// group/auto went to, DefaultGroup that group.
	Role         string `json:"role,omitempty"`
	Defaulted    string `json:"defaulted,omitempty"`
	DefaultGroup string `json:"default_group,omitempty"`
	// Rules are the group's thresholds, when it has any.
	Rules *TryRules `json:"rules,omitempty"`
	// Paused are the accounts, all paused, when that is why nothing serves.
	Paused []string `json:"paused,omitempty"`
}

// TryRules are a group's own rules a dry run applied.
type TryRules struct {
	Group       string `json:"group"`
	SwitchBelow int    `json:"switch_below,omitempty"`
	SwitchAfter int    `json:"switch_after,omitempty"`
	Listed      bool   `json:"listed,omitempty"`
}

// TrySeat is one account the dry run would try.
type TrySeat struct {
	Provider            string  `json:"provider"`
	Model               string  `json:"model"`
	AccountID           string  `json:"account_id"`
	Account             string  `json:"account"`
	Used                float64 `json:"used_percent"`
	Fallback            bool    `json:"fallback,omitempty"`
	CostTier            string  `json:"cost_tier,omitempty"`
	TierReason          string  `json:"tier_reason,omitempty"`
	LongWindowProtected bool    `json:"long_window_protected,omitempty"`
	NativeHarness       bool    `json:"native_harness,omitempty"`
	// Skip is why the router left a skipped account out: "paused",
	// "spent", "resting" or "not_listed" ("" from an older Hub).
	Skip string `json:"skip,omitempty"`
	// Moved: the group's thresholds put it behind the others, "low"
	// (allowance under SwitchBelow) or "errors" (Errors in a row).
	Moved  string  `json:"moved,omitempty"`
	Errors int     `json:"errors,omitempty"`
	Price  float64 `json:"price,omitempty"` // list price, USD per million in and out (cheapest)
}

// ImportPreview is gateway.ImportPreview.
type ImportPreview struct {
	Added      []string          `json:"added"`
	Replaced   []string          `json:"replaced"`
	Same       []string          `json:"same,omitempty"`
	Missing    []MissingRef      `json:"missing,omitempty"`
	Dropped    []string          `json:"dropped,omitempty"`
	NoAccount  []MissingSeat     `json:"no_account,omitempty"`
	Failover   string            `json:"failover,omitempty"`
	Strategies map[string]string `json:"strategies,omitempty"`
	Aliases    map[string]string `json:"aliases,omitempty"`
	Applied    bool              `json:"applied,omitempty"`
}

// MissingSeat is a group's candidate held to an account this machine
// lacks: the import leaves it out.
type MissingSeat struct {
	Group   string `json:"group"`
	Ref     string `json:"ref"`
	Account string `json:"account"`
}

// MissingRef is a ref the file names that this pool lacks.
type MissingRef struct {
	Ref    string   `json:"ref"`
	Groups []string `json:"groups"`
}

// gwError is the gateway's answer to a refused change, as it says it.
type gwError struct{ s string }

func (e *gwError) Error() string { return e.s }

// call sends one request to the gateway and decodes a JSON answer into
// out (nil: none).
func (l *Live) call(ctx context.Context, method, path string, body any, out any) (int, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(l.gateway.Base, "/")+path, rd)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := httpClient(l.gateway.HTTP).Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if res.StatusCode >= 300 {
		return res.StatusCode, &gwError{strings.TrimSpace(string(b))}
	}
	if out != nil && len(b) > 0 {
		return res.StatusCode, json.Unmarshal(b, out)
	}
	return res.StatusCode, nil
}

// groupBody is what PUT /paddock/groups/{id} takes.
func groupBody(g Group) map[string]any {
	m := map[string]any{"models": g.Models, "strategy": g.Strategy}
	if g.Models == nil {
		m["models"] = []string{}
	}
	if g.Tiers != nil {
		m["tiers"] = g.Tiers
	}
	if g.Fallback != "" {
		m["fallback"] = g.Fallback
	}
	if g.Auto {
		m["auto"] = true
	}
	if g.AllowScarce {
		m["allow_scarce"] = true
	}
	if len(g.Seats) > 0 {
		m["seats"] = g.Seats
	}
	if g.SwitchBelow > 0 {
		m["switch_below"] = g.SwitchBelow
	}
	if g.SwitchAfter > 0 {
		m["switch_after"] = g.SwitchAfter
	}
	if len(g.DefaultFor) > 0 {
		m["default_for"] = g.DefaultFor
	}
	if g.CrossVendor {
		m["cross_vendor"] = true
	}
	return m
}

func (l *Live) PutGroup(ctx context.Context, g Group, create bool) error {
	path := "/paddock/groups/" + url.PathEscape(g.ID)
	if create {
		path += "?new=1"
	}
	if _, err := l.call(ctx, http.MethodPut, path, groupBody(g), nil); err != nil {
		return err
	}
	l.notify(Change{Kind: "workspace"})
	return nil
}

func (l *Live) DeleteGroup(ctx context.Context, id string, force bool) error {
	path := "/paddock/groups/" + url.PathEscape(id)
	if force {
		path += "?force=1"
	}
	code, err := l.call(ctx, http.MethodDelete, path, nil, nil)
	if code == http.StatusConflict {
		var used struct {
			UsedBy []string `json:"used_by"`
		}
		var ge *gwError
		if errors.As(err, &ge) && json.Unmarshal([]byte(ge.s), &used) == nil {
			return &InUse{used.UsedBy}
		}
	}
	if err != nil {
		return err
	}
	l.notify(Change{Kind: "workspace"})
	return nil
}

func (l *Live) TryRoute(ctx context.Context, model, shape string) (*TryResult, error) {
	return l.TryRouteForHarness(ctx, model, "", shape)
}

func (l *Live) TryRouteForHarness(ctx context.Context, model, harness, shape string) (*TryResult, error) {
	return l.TryRouteAs(ctx, model, harness, "", shape)
}

func (l *Live) TryRouteAs(ctx context.Context, model, harness, role, shape string) (*TryResult, error) {
	var out TryResult
	req := map[string]string{"model": model, "shape": shape}
	if harness != "" {
		req["harness"] = harness
	}
	if role != "" {
		req["role"] = role
	}
	_, err := l.call(ctx, http.MethodPost, "/paddock/route/try", req, &out)
	return &out, err
}

func (l *Live) PoolSummary(ctx context.Context) (*PoolSummary, error) {
	var out PoolSummary
	_, err := l.call(ctx, http.MethodGet, "/paddock/pool/summary", nil, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (l *Live) ExportRouting(ctx context.Context) ([]byte, error) {
	var raw json.RawMessage
	if _, err := l.call(ctx, http.MethodGet, "/paddock/routing/export", nil, &raw); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, raw, "", "  "); err != nil {
		return nil, err
	}
	buf.WriteByte('\n')
	return buf.Bytes(), nil
}

// ErrNotRouting is a file that is not a Paddock routing export.
var ErrNotRouting = errors.New("this is not a Paddock routing file")

// checkRoutingFile reads file as an export, before anything is sent.
func checkRoutingFile(file []byte) error {
	var f struct {
		Version int `json:"paddock_routing"`
	}
	if json.Unmarshal(file, &f) != nil || f.Version == 0 {
		return ErrNotRouting
	}
	return nil
}

func (l *Live) ImportRouting(ctx context.Context, file []byte, mapping map[string]string, apply bool) (*ImportPreview, error) {
	if err := checkRoutingFile(file); err != nil {
		return nil, err
	}
	var out ImportPreview
	_, err := l.call(ctx, http.MethodPost, "/paddock/routing/import",
		map[string]any{"file": json.RawMessage(file), "map": mapping, "apply": apply}, &out)
	if err == nil && apply {
		l.notify(Change{Kind: "workspace"})
	}
	return &out, err
}

func (l *Live) UndoImport(ctx context.Context) error {
	if _, err := l.call(ctx, http.MethodPost, "/paddock/routing/undo", nil, nil); err != nil {
		return err
	}
	l.notify(Change{Kind: "workspace"})
	return nil
}

// ---- the sample workspace ----

// groupUsers is where a group is named among groups.
func groupUsers(gs []Group, id string) []string {
	ref := "group/" + id
	var out []string
	for _, g := range gs {
		if g.ID == id {
			continue
		}
		uses := slices.Contains(g.Models, ref) || g.Fallback == ref
		if t := g.Tiers; t != nil && (t.Light == ref || t.Standard == ref || t.Heavy == ref) {
			uses = true
		}
		if uses {
			out = append(out, "group/"+g.ID)
		}
	}
	return out
}

// mockAutomatic is the sample's automatic groups, as the gateway computes them.
func mockAutomatic(id string) (Group, bool) {
	for _, g := range mockGroups() {
		if g.ID == id && g.Automatic {
			return g, true
		}
	}
	return Group{}, false
}

func (m *Mock) PutGroup(ctx context.Context, g Group, create bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	defer m.notify(Change{Kind: "workspace"})
	gs := m.st.ws.Groups
	i := slices.IndexFunc(gs, func(x Group) bool { return x.ID == g.ID })
	if create && (i >= 0 || IsAutomaticGroup("group/"+g.ID)) {
		return &gwError{g.ID + " is taken"}
	}
	if len(g.Models) == 0 && g.Tiers == nil {
		return &gwError{"a group needs at least one model"}
	}
	if i >= 0 && gs[i].Automatic {
		cur := gs[i]
		cur.Customised = true
		if g.Tiers != nil {
			t := *g.Tiers
			cur.Tiers = &t
			for _, tier := range []string{"light", "standard", "heavy"} {
				if r := t.Ref(tier); r != "" && !strings.HasPrefix(r, "group/") {
					cur.Picks[tier] = r
				}
			}
		}
		if g.Auto && len(g.Models) > 0 {
			cur.Models = append(slices.Clone(g.Models), slices.DeleteFunc(slices.Clone(cur.Models), func(r string) bool { return slices.Contains(g.Models, r) })...)
			cur.Picks = map[string]string{"": g.Models[0]}
		}
		gs[i] = cur
		return nil
	}
	if i >= 0 {
		gs[i] = g
	} else {
		m.st.ws.Groups = append(gs, g)
	}
	m.st.ws.Models = modelList(mockModelIDs, m.st.ws.Groups)
	return nil
}

func (m *Mock) DeleteGroup(ctx context.Context, id string, force bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	gs := m.st.ws.Groups
	i := slices.IndexFunc(gs, func(x Group) bool { return x.ID == id })
	if i < 0 {
		return &gwError{"no group " + id}
	}
	if gs[i].Automatic {
		if a, ok := mockAutomatic(id); ok {
			gs[i] = a
		}
	} else {
		if used := groupUsers(gs, id); len(used) > 0 && !force {
			return &InUse{used}
		}
		m.st.ws.Groups = slices.Delete(gs, i, i+1)
		m.st.ws.Models = modelList(mockModelIDs, m.st.ws.Groups)
	}
	m.notify(Change{Kind: "workspace"})
	return nil
}

// SetTiers in the sample: the group's tiers, made when missing.
func (m *Mock) SetTiers(ctx context.Context, group string, tiers *Tiers) error {
	if tiers == nil {
		return m.DeleteGroup(ctx, group, true)
	}
	m.mu.Lock()
	i := slices.IndexFunc(m.st.ws.Groups, func(x Group) bool { return x.ID == group })
	m.mu.Unlock()
	return m.PutGroup(ctx, Group{ID: group, Models: []string{}, Tiers: tiers}, i < 0)
}

// TryRoute in the sample: the tier a shape scores, and the group's first models.
func (m *Mock) TryRoute(ctx context.Context, model, shape string) (*TryResult, error) {
	return m.TryRouteForHarness(ctx, model, "", shape)
}

func (m *Mock) TryRouteForHarness(ctx context.Context, model, harness, shape string) (*TryResult, error) {
	return m.TryRouteAs(ctx, model, harness, "", shape)
}

// TryRouteAs in the sample: the gateway's group rules, roughly: the
// default for role, the listed accounts, the switch threshold.
func (m *Mock) TryRouteAs(ctx context.Context, model, harness, role, shape string) (*TryResult, error) {
	m.mu.Lock()
	gs := slices.Clone(m.st.ws.Groups)
	accts := slices.Clone(m.st.ws.Accounts)
	m.mu.Unlock()
	res := &TryResult{Model: model, RoutedAs: model, Strategy: "smart", Role: role}
	find := func(ref string) (Group, bool) {
		i := slices.IndexFunc(gs, func(g Group) bool { return "group/"+g.ID == ref })
		if i < 0 {
			return Group{}, false
		}
		return gs[i], true
	}
	if model == "group/auto" && role != "" {
		for _, g := range gs {
			if slices.Contains(g.DefaultFor, role) {
				res.Defaulted, res.DefaultGroup, res.RoutedAs = role, g.ID, "group/"+g.ID
				model = res.RoutedAs
				break
			}
		}
	}
	g, ok := find(model)
	if ok && g.Tiers != nil {
		tier := map[string][2]string{
			"short": {"light", `short prompt, "rename"`},
			"heavy": {"heavy", `effort high, long prompt, "refactor"`},
			"tools": {"standard", "no strong signal"},
		}[shape]
		res.Tier, res.TierReason = tier[0], tier[1]
		res.RoutedAs = g.Tiers.Ref(res.Tier)
		g, ok = find(res.RoutedAs)
	}
	refs := []string{res.RoutedAs}
	var moved []TrySeat
	if ok {
		refs = g.Models
		if g.Strategy != "" {
			res.Strategy = g.Strategy
		}
		if len(g.Seats) > 0 || g.SwitchBelow > 0 || g.SwitchAfter > 0 {
			res.Rules = &TryRules{Group: g.ID, SwitchBelow: g.SwitchBelow, SwitchAfter: g.SwitchAfter, Listed: len(g.Seats) > 0}
		}
	}
	listed := func(ref, acct string) bool {
		if !ok || len(g.Seats) == 0 {
			return true
		}
		named := false
		for _, s := range g.Seats {
			if s.Ref == ref {
				named = true
				if s.Account == "" || s.Account == acct {
					return true
				}
			}
		}
		return !named
	}
	allPaused := true
	for _, r := range refs {
		pid, model, _ := strings.Cut(r, "/")
		for _, a := range accts {
			if a.Provider != pid {
				continue
			}
			used := -1.0
			for _, w := range a.Windows {
				used = max(used, w.UsedPercent)
			}
			s := TrySeat{
				Provider:            pid,
				Model:               model,
				AccountID:           strings.TrimPrefix(a.ID, pid+"/"),
				Account:             a.Label,
				Used:                used,
				CostTier:            a.CostTier,
				TierReason:          a.TierReason,
				LongWindowProtected: a.LongWindowProtected,
				NativeHarness:       harness != "" && strings.EqualFold(pid, harness),
			}
			switch {
			case !listed(r, s.AccountID):
				s.Skip = "not_listed"
				res.Skipped = append(res.Skipped, s)
				continue
			case a.Paused:
				s.Skip = "paused"
				res.Skipped = append(res.Skipped, s)
				res.Paused = append(res.Paused, pid+"/"+s.AccountID)
				continue
			}
			allPaused = false
			switch {
			case used >= 100:
				s.Skip = "spent"
				res.Skipped = append(res.Skipped, s)
			case a.RestUntil.After(time.Now()):
				s.Skip = "resting"
				res.Skipped = append(res.Skipped, s)
			case ok && g.SwitchBelow > 0 && used >= 0 && 100-used < float64(g.SwitchBelow):
				s.Moved = "low"
				moved = append(moved, s)
			default:
				res.Seats = append(res.Seats, s)
			}
		}
	}
	res.Seats = append(res.Seats, moved...)
	if len(res.Seats) == 0 {
		if allPaused && len(res.Paused) > 0 {
			res.Nothing = "every account for it is paused"
			return res, nil
		}
		res.Paused = nil
		res.Nothing = "every account for it is resting or used up"
		return res, nil
	}
	res.Paused = nil
	res.NoSticky = true
	s := res.Seats[0]
	head := res.Tier
	if head != "" {
		head += ": " + res.TierReason
	} else {
		head = map[string]string{"group/best": "strongest available", "group/fast": "fastest available", "group/balanced": "mid-strength"}[model]
		if head == "" {
			head = model
		}
	}
	res.Decision = fmt.Sprintf("%s → %s on %s, its quota renews soonest", head, s.Model, s.Account)
	return res, nil
}

// mockExport is the sample's routing setup, as the gateway exports it.
func (m *Mock) mockExport() map[string]any {
	var gs []map[string]any
	for _, g := range m.st.ws.Groups {
		if g.Automatic && !g.Customised {
			continue
		}
		b := groupBody(g)
		b["id"] = g.ID
		gs = append(gs, b)
	}
	return map[string]any{"paddock_routing": 1, "groups": gs, "failover": m.st.ws.Failover}
}

func (m *Mock) ExportRouting(ctx context.Context) ([]byte, error) {
	m.mu.Lock()
	f := m.mockExport()
	m.mu.Unlock()
	return json.MarshalIndent(f, "", "  ")
}

func (m *Mock) ImportRouting(ctx context.Context, file []byte, mapping map[string]string, apply bool) (*ImportPreview, error) {
	if err := checkRoutingFile(file); err != nil {
		return nil, err
	}
	var f struct {
		Groups   []Group `json:"groups"`
		Failover string  `json:"failover"`
	}
	if err := json.Unmarshal(file, &f); err != nil {
		return nil, ErrNotRouting
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	providers := map[string]bool{}
	for _, a := range m.st.ws.Accounts {
		providers[a.Provider] = true
	}
	has := func(ref string) bool {
		if id, ok := strings.CutPrefix(ref, "group/"); ok {
			return slices.ContainsFunc(m.st.ws.Groups, func(g Group) bool { return g.ID == id }) ||
				slices.ContainsFunc(f.Groups, func(g Group) bool { return g.ID == id })
		}
		pid, _, _ := strings.Cut(ref, "/")
		return providers[pid]
	}
	pv := &ImportPreview{}
	missing := map[string][]string{}
	var out []Group
	for _, g := range f.Groups {
		var models []string
		for _, r := range g.Models {
			if has(r) {
				models = append(models, r)
				continue
			}
			missing[r] = append(missing[r], g.ID)
			if to := mapping[r]; to != "" && has(to) {
				models = append(models, to)
			}
		}
		g.Models = models
		if len(models) == 0 && g.Tiers == nil {
			pv.Dropped = append(pv.Dropped, g.ID)
			continue
		}
		if slices.ContainsFunc(m.st.ws.Groups, func(x Group) bool { return x.ID == g.ID }) {
			pv.Replaced = append(pv.Replaced, g.ID)
		} else {
			pv.Added = append(pv.Added, g.ID)
		}
		out = append(out, g)
	}
	for r, gs := range missing {
		pv.Missing = append(pv.Missing, MissingRef{Ref: r, Groups: gs})
	}
	slices.SortFunc(pv.Missing, func(a, b MissingRef) int { return strings.Compare(a.Ref, b.Ref) })
	if f.Failover != "" && f.Failover != m.st.ws.Failover {
		pv.Failover = f.Failover
	}
	if !apply {
		return pv, nil
	}
	was := slices.Clone(m.st.ws.Groups)
	m.undo = &mockUndo{groups: was, failover: m.st.ws.Failover}
	for _, g := range out {
		if i := slices.IndexFunc(m.st.ws.Groups, func(x Group) bool { return x.ID == g.ID }); i >= 0 {
			auto := m.st.ws.Groups[i].Automatic
			g.Automatic, g.Customised = auto, auto
			m.st.ws.Groups[i] = g
		} else {
			m.st.ws.Groups = append(m.st.ws.Groups, g)
		}
	}
	if f.Failover != "" {
		m.st.ws.Failover = f.Failover
	}
	m.st.ws.Models = modelList(mockModelIDs, m.st.ws.Groups)
	pv.Applied = true
	m.notify(Change{Kind: "workspace"})
	return pv, nil
}

// mockUndo is the sample's setup before its last import.
type mockUndo struct {
	groups   []Group
	failover string
}

func (m *Mock) UndoImport(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.undo == nil {
		return &gwError{"no import to undo"}
	}
	m.st.ws.Groups, m.st.ws.Failover = m.undo.groups, m.undo.failover
	m.st.ws.Models = modelList(mockModelIDs, m.st.ws.Groups)
	m.undo = nil
	m.notify(Change{Kind: "workspace"})
	return nil
}

func (m *Mock) PoolSummary(ctx context.Context) (*PoolSummary, error) {
	m.mu.Lock()
	accts := slices.Clone(m.st.ws.Accounts)
	m.mu.Unlock()
	now := time.Now().UTC()
	out := &PoolSummary{At: now, Harnesses: map[string]HarnessRecommendation{}}
	byProv := map[string]*ProviderSummary{}
	for _, a := range accts {
		ps := byProv[a.Provider]
		if ps == nil {
			ps = &ProviderSummary{ID: a.Provider, Kind: a.Kind, BillingKind: a.Category, BestRemainingPct: -1, CostTier: a.CostTier}
			byProv[a.Provider] = ps
		}
		if a.RestUntil.After(now) {
			ps.RestingAccounts++
			continue
		}
		ps.HealthyAccounts++
		if a.LongWindowProtected {
			ps.ProtectedAccounts++
		}
		if a.OffPeak {
			ps.OffPeak = true
		}
		for _, w := range a.Windows {
			rem := max(100-w.UsedPercent, 0)
			if ps.BestRemainingPct < 0 || rem > ps.BestRemainingPct {
				ps.BestRemainingPct = rem
			}
			if !w.ResetAt.IsZero() && (ps.SoonestResetAt.IsZero() || w.ResetAt.Before(ps.SoonestResetAt)) {
				ps.SoonestResetAt = w.ResetAt
			}
		}
	}
	for _, ps := range byProv {
		out.Providers = append(out.Providers, *ps)
	}
	slices.SortFunc(out.Providers, func(a, b ProviderSummary) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

// Ref is the ref for tier "light", "standard" or "heavy".
func (t *Tiers) Ref(tier string) string {
	if t == nil {
		return ""
	}
	switch tier {
	case "light":
		return t.Light
	case "heavy":
		return t.Heavy
	}
	return t.Standard
}
