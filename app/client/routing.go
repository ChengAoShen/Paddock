package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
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
	Slots      []TrySlot `json:"seats"`
	Skipped    []TrySlot `json:"skipped,omitempty"`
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

// TrySlot is one account the dry run would try.
type TrySlot struct {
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
	NoAccount  []MissingSlot     `json:"no_account,omitempty"`
	Failover   string            `json:"failover,omitempty"`
	Strategies map[string]string `json:"strategies,omitempty"`
	Aliases    map[string]string `json:"aliases,omitempty"`
	Applied    bool              `json:"applied,omitempty"`
}

// MissingSlot is a group's candidate held to an account this machine
// lacks: the import leaves it out.
type MissingSlot struct {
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

// GroupBody is what PUT /paddock/groups/{id} takes.
func GroupBody(g Group) map[string]any {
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
	if len(g.Slots) > 0 {
		m["seats"] = g.Slots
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
	if _, err := l.call(ctx, http.MethodPut, path, GroupBody(g), nil); err != nil {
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

// CheckRoutingFile reads file as an export, before anything is sent.
func CheckRoutingFile(file []byte) error {
	var f struct {
		Version int `json:"paddock_routing"`
	}
	if json.Unmarshal(file, &f) != nil || f.Version == 0 {
		return ErrNotRouting
	}
	return nil
}

func (l *Live) ImportRouting(ctx context.Context, file []byte, mapping map[string]string, apply bool) (*ImportPreview, error) {
	if err := CheckRoutingFile(file); err != nil {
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
