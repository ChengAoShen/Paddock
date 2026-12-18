package gateway

// Groups made, changed and removed at run time (the Routing page's group
// editor), a dry run of where a request would go (route/try; the page's
// "Try it" block is gone, app/client still offers it), and the routing
// setup's export and import.
//
//	PUT    /paddock/groups/{id}[?new=1]  a group, whole (config.Group)
//	DELETE /paddock/groups/{id}[?force=1] a custom group, or an automatic
//	                                      group's customisation (a reset)
//	POST   /paddock/route/try            {"model", "shape"|"request"}
//	GET    /paddock/routing/export       the routing setup (RoutingFile)
//	POST   /paddock/routing/import       {"file", "map", "apply"}
//	POST   /paddock/routing/undo         the setup before the last import
//
// There is no strategy language: a group is members with one of the
// strategies (pool.Strategies), or difficulty tiers.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"paddock/internal/config"
	"paddock/internal/pool"
)

var groupID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// errStatus is an error with the HTTP status it answers with.
type errStatus struct {
	code int
	msg  string
}

func (e errStatus) Error() string { return e.msg }

func bad(format string, a ...any) error {
	return errStatus{http.StatusBadRequest, fmt.Sprintf(format, a...)}
}

func writeErr(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError
	var es errStatus
	if errors.As(err, &es) {
		code = es.code
	}
	http.Error(w, err.Error(), code)
}

// knownRef says whether ref names something routing knows: a group
// (configured, automatic, or among extra), or a model of a provider.
func (g *Gateway) knownRef(ref string, extra map[string]bool) bool {
	if id, ok := strings.CutPrefix(ref, "group/"); ok {
		if extra[id] || IsAutomatic(id) {
			return true
		}
		_, ok := g.configured(id)
		return ok
	}
	pid, _, ok := strings.Cut(ref, "/")
	return ok && g.provider(pid) != nil
}

// checkGroup validates gr before it is saved; others are the other
// groups' ids, which refs may name.
func (g *Gateway) checkGroup(gr *config.Group, extra map[string]bool) error {
	if !groupID.MatchString(gr.ID) {
		return bad("a group's name is lowercase letters, digits and dashes")
	}
	if !validStrategy(gr.Strategy) {
		return bad("unknown strategy %s", gr.Strategy)
	}
	if err := g.checkGroupRules(gr); err != nil {
		return err
	}
	gr.Models = dedupe(gr.Models)
	if gr.Models == nil {
		gr.Models = []string{}
	}
	self := "group/" + gr.ID
	refs := slices.Clone(gr.Models)
	if t := gr.Tiers; t != nil {
		t.Light, t.Standard, t.Heavy = strings.TrimSpace(t.Light), strings.TrimSpace(t.Standard), strings.TrimSpace(t.Heavy)
		if tierDefault(t) == "" {
			gr.Tiers = nil
		} else {
			refs = append(refs, t.Light, t.Standard, t.Heavy)
		}
	}
	if gr.Fallback = strings.TrimSpace(gr.Fallback); gr.Fallback != "" {
		refs = append(refs, gr.Fallback)
	}
	if len(gr.Models) == 0 && gr.Tiers == nil && !(gr.Auto && IsAutomatic(gr.ID) && (gr.AllowScarce || gr.CrossVendor)) {
		return bad("a group needs at least one model")
	}
	for _, r := range refs {
		if r == "" {
			continue
		}
		if r == self {
			return bad("a group cannot name itself")
		}
		if !g.knownRef(r, extra) {
			return bad("%s is not in the pool", r)
		}
	}
	if gr.Auto && (!IsAutomatic(gr.ID) || gr.ID == AutoGroup) {
		gr.Auto = false
	}
	return nil
}

// saveGroups applies change to the groups in gateway.json and to those
// in force, both or neither.
func (g *Gateway) saveGroups(change func([]config.Group) ([]config.Group, error)) error {
	settingsFileMu.Lock()
	defer settingsFileMu.Unlock()
	return g.saveGroupsLocked(change)
}

// saveGroupsLocked is saveGroups; the caller holds settingsFileMu.
func (g *Gateway) saveGroupsLocked(change func([]config.Group) ([]config.Group, error)) error {
	g.gmu.Lock()
	defer g.gmu.Unlock()
	cur := make([]config.Group, 0, len(g.groups))
	for _, gr := range g.groups {
		cur = append(cur, gr)
	}
	slices.SortFunc(cur, func(a, b config.Group) int { return strings.Compare(a.ID, b.ID) })
	next, err := change(cur)
	if err != nil {
		return err
	}
	if p := SettingsPath(); p != "" {
		var file struct {
			Groups []config.Group `json:"groups"`
		}
		if b, err := os.ReadFile(p); err == nil && len(b) > 0 {
			if err := json.Unmarshal(b, &file); err != nil {
				return err
			}
		}
		fg, err := change(file.Groups)
		if err != nil {
			return err
		}
		if fg == nil {
			fg = []config.Group{}
		}
		if err := setJSONKeyLocked(p, "groups", fg); err != nil {
			return err
		}
	}
	g.groups = map[string]config.Group{}
	for _, gr := range next {
		g.groups[gr.ID] = gr
	}
	return nil
}

// putGroup saves a group whole; ?new=1 refuses a name in use.
func (g *Gateway) putGroup(w http.ResponseWriter, r *http.Request) {
	var gr config.Group
	if err := json.NewDecoder(r.Body).Decode(&gr); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	gr.ID = r.PathValue("id")
	creating := r.URL.Query().Get("new") == "1"
	if creating {
		if IsAutomatic(gr.ID) {
			writeErr(w, bad("%s is an automatic group's name", gr.ID))
			return
		}
		if _, ok := g.configured(gr.ID); ok {
			writeErr(w, errStatus{http.StatusConflict, gr.ID + " is taken"})
			return
		}
	}
	if err := g.checkGroup(&gr, nil); err != nil {
		writeErr(w, err)
		return
	}
	err := g.saveGroups(func(gs []config.Group) ([]config.Group, error) {
		out := slices.DeleteFunc(slices.Clone(gs), func(x config.Group) bool { return x.ID == gr.ID })
		return onlyDefault(append(out, gr), gr), nil
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(gr)
}

// usedBy is where a group is named in the routing setup: other groups
// and aliases.
func (g *Gateway) usedBy(id string) []string {
	ref := "group/" + id
	var out []string
	for _, gr := range g.groupList() {
		if gr.ID == id {
			continue
		}
		uses := slices.Contains(gr.Models, ref) || gr.Fallback == ref
		if t := gr.Tiers; t != nil && (t.Light == ref || t.Standard == ref || t.Heavy == ref) {
			uses = true
		}
		if uses {
			out = append(out, "group/"+gr.ID)
		}
	}
	for a, to := range g.cfg.Aliases {
		if to == ref {
			out = append(out, a)
		}
	}
	slices.Sort(out)
	return out
}

// deleteGroup removes a configured group: a custom one goes, an automatic
// one's customisation is undone. A custom group other groups name is
// kept unless ?force=1 (409 with the list).
func (g *Gateway) deleteGroup(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := g.configured(id); !ok {
		if IsAutomatic(id) {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		http.Error(w, "no group "+id, http.StatusNotFound)
		return
	}
	if !IsAutomatic(id) && r.URL.Query().Get("force") != "1" {
		if used := g.usedBy(id); len(used) > 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "in use", "used_by": used})
			return
		}
	}
	err := g.saveGroups(func(gs []config.Group) ([]config.Group, error) {
		return slices.DeleteFunc(slices.Clone(gs), func(x config.Group) bool { return x.ID == id }), nil
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- the dry run ----

// Shapes are sample requests for the dry run.
var Shapes = map[string]string{
	"short": `{"messages":[{"role":"user","content":"rename foo to bar"}]}`,
	"heavy": `{"messages":[{"role":"user","content":"Refactor the scheduler's architecture and explain why it deadlocks. ` +
		strings.Repeat("Here is more of the context the agent sent along. ", 60) + `"}],"output_config":{"effort":"high"},"tools":[{"name":"edit"}]}`,
	"tools": `{"messages":[{"role":"user","content":"add a --verbose flag to the command line tool that prints each step"},` +
		`{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"read","input":{"path":"main.go"}}]},` +
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"package main"}]}],"tools":[{"name":"read"},{"name":"edit"},{"name":"bash"}]}`,
}

// TrySlot is one account the dry run would try, in order.
type TrySlot struct {
	Provider            string  `json:"provider"`
	Model               string  `json:"model"`
	AccountID           string  `json:"account_id"`
	Account             string  `json:"account"`
	Used                float64 `json:"used_percent"` // of the fullest window that limits the model; -1 unknown
	Fallback            bool    `json:"fallback,omitempty"`
	CostTier            string  `json:"cost_tier,omitempty"`
	TierReason          string  `json:"tier_reason,omitempty"`
	LongWindowProtected bool    `json:"long_window_protected,omitempty"`
	NativeHarness       bool    `json:"native_harness,omitempty"`
	// Skip is why plan left a skipped account out (SkipPaused,
	// SkipSpent, SkipResting, SkipNotListed); "" for a slot it would try.
	Skip string `json:"skip,omitempty"`
	// Moved is why the group's thresholds put this slot behind the
	// others (MovedLow, MovedErrors); Errors is its errors in a row.
	Moved  string `json:"moved,omitempty"`
	Errors int    `json:"errors,omitempty"`
	// Price is the model's list price, USD per million tokens in and
	// out, when the group picks the cheapest (0 unknown).
	Price float64 `json:"price,omitempty"`
}

// TryRules are the group's own rules the dry run applied.
type TryRules struct {
	Group       string `json:"group"`
	SwitchBelow int    `json:"switch_below,omitempty"`
	SwitchAfter int    `json:"switch_after,omitempty"`
	// Listed: the group names candidates with accounts.
	Listed bool `json:"listed,omitempty"`
}

// TryResult is where a request would go now, and why.
type TryResult struct {
	Model      string `json:"model"`
	Tier       string `json:"tier,omitempty"`
	TierReason string `json:"tier_reason,omitempty"`
	// TierFallback: the tier scored serves nothing; what it goes to instead.
	TierFallback string    `json:"tier_fallback,omitempty"`
	RoutedAs     string    `json:"routed_as"`
	Strategy     string    `json:"strategy"`
	Slots        []TrySlot `json:"seats"`
	// Skipped are the accounts left out now: resting or used up.
	Skipped  []TrySlot `json:"skipped,omitempty"`
	Decision string    `json:"decision,omitempty"`
	// NoSticky: the dry run has no conversation, so it ignores stickiness;
	// a conversation already on an account stays there.
	NoSticky bool `json:"no_sticky,omitempty"`
	// Nothing says why nothing would serve it.
	Nothing string `json:"nothing,omitempty"`
	// Role is who the dry run asked as (lead, teammates, titles; "" no
	// one), and Defaulted the role whose default group group/auto went
	// to (Group.DefaultFor), with DefaultGroup that group.
	Role         string `json:"role,omitempty"`
	Defaulted    string `json:"defaulted,omitempty"`
	DefaultGroup string `json:"default_group,omitempty"`
	// Rules are the group's thresholds and candidates, when it has any.
	Rules *TryRules `json:"rules,omitempty"`
	// Paused are the accounts, every one paused, when that is why nothing
	// would serve it.
	Paused []string `json:"paused,omitempty"`
}

// Try is where a request for model, shaped as raw (an Anthropic Messages
// body; the model in it is replaced), would go now: the routing's own
// code, with nothing sent, counted or remembered.
func (g *Gateway) Try(ctx context.Context, model string, raw []byte) (TryResult, error) {
	return g.TryForHarness(ctx, model, "", raw)
}

// TryForHarness is Try evaluated for a specific agent harness (codex, claude,
// gemini, or "" for neutral), powering the Routing UI's live landing preview.
func (g *Gateway) TryForHarness(ctx context.Context, model, harness string, raw []byte) (TryResult, error) {
	return g.TryAs(ctx, model, harness, "", raw)
}

// TryAs is TryForHarness asked as role (config.DefaultRoles, or "").
func (g *Gateway) TryAs(ctx context.Context, model, harness, role string, raw []byte) (TryResult, error) {
	if role != "" && !slices.Contains(config.DefaultRoles, role) {
		return TryResult{}, bad("role is lead, teammates or titles")
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return TryResult{}, bad("the sample is not a request: %v", err)
	}
	m["model"] = model
	if _, ok := m["max_tokens"]; !ok {
		m["max_tokens"] = 1024
	}
	raw, _ = json.Marshal(m)
	in := &inbound{raw: raw, model: model, harness: normalizeHarness(harness)}
	if err := json.Unmarshal(raw, &in.hub); err != nil {
		return TryResult{}, bad("the sample is not a request: %v", err)
	}
	in.background = isBackgroundRequest(in.hub, in.model, in.compact)
	used := g.applyDefault(in, role)
	g.pickTier(ctx, in)
	res := TryResult{Model: model, Tier: in.tier, TierReason: in.tierWhy, TierFallback: in.tierFallback, RoutedAs: in.routeAs(), Role: role}
	if used != "" {
		res.Defaulted, res.DefaultGroup = used, strings.TrimPrefix(in.model, "group/")
	}
	targets := g.Resolve(ctx, in.routeAs())
	if g.shouldFilterScarce(in) {
		targets = filterScarceTargets(targets)
	}
	if len(targets) == 0 {
		res.Nothing = "nothing in the pool serves " + model
		return res, nil
	}
	res.Strategy = g.orderFor(in.routeAs(), targets)
	v, _ := g.turns.Load(in.routeAs())
	var turn uint64
	if c, ok := v.(interface{ Load() uint64 }); ok {
		turn = c.Load()
	}
	p := g.plan(in, targets, turn)
	now := pool.Now()
	if gr := p.rules; gr != nil {
		res.Rules = &TryRules{Group: gr.ID, SwitchBelow: gr.SwitchBelow, SwitchAfter: gr.SwitchAfter, Listed: len(gr.Slots) > 0}
	}
	cheap := res.Strategy == pool.Cheapest
	ts := func(s slot) TrySlot {
		used, _ := s.a.State.UsedFor(s.t.Model)
		bill := s.billing
		if bill.Kind == "" {
			bill = g.billingOf(s.t.Provider)
		}
		cost := pool.ClassifyAccount(&s.a.State, bill, s.t.Model, now)
		out := TrySlot{
			Provider:            s.t.Provider.ID(),
			Model:               s.t.Model,
			AccountID:           s.a.ID,
			Account:             s.a.Label,
			Used:                used,
			Fallback:            s.t.fallback,
			CostTier:            string(cost.Tier),
			TierReason:          cost.Reason,
			LongWindowProtected: cost.LongWindowProtected,
			NativeHarness:       in.harness != "" && matchesHarness(in.harness, s.t),
			Moved:               p.moved[slotKey(s.t, s.a)],
			Errors:              s.a.State.FailStreak(now),
		}
		if cheap {
			if pr := listPrice(g.prices, s.t.Model); pr > 0 {
				out.Price = pr
			}
		}
		return out
	}
	kept := map[string]bool{}
	for _, s := range p.ordered {
		res.Slots = append(res.Slots, ts(s))
		kept[s.t.String()+"|"+s.a.ID] = true
	}
	for i, t := range targets {
		for _, a := range t.Provider.Accounts() {
			if !kept[t.String()+"|"+a.ID] {
				s := ts(slot{t: t, a: a, ti: i})
				s.Skip = p.skips[slotKey(t, a)]
				res.Skipped = append(res.Skipped, s)
			}
		}
	}
	if len(p.ordered) == 0 && ownLoginOut(targets) {
		res.Nothing = OwnLoginOut
		return res, nil
	}
	if len(p.ordered) == 0 && noAccount(targets) {
		res.Nothing = NoAccount
		return res, nil
	}
	if paused := p.allPaused(); len(paused) > 0 {
		res.Nothing, res.Paused = "every account for it is paused", paused
		return res, nil
	}
	if len(p.ordered) == 0 {
		res.Nothing = "every account for it is resting or used up"
		return res, nil
	}
	res.NoSticky = true
	first := p.ordered[0]
	res.Decision, _ = g.decide(in, targets, first, 0, 1, p.stuck, p.ranked)
	return res, nil
}

func (g *Gateway) tryRoute(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Model   string          `json:"model"`
		Harness string          `json:"harness"`
		Role    string          `json:"role"`
		Shape   string          `json:"shape"`
		Request json.RawMessage `json:"request"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Model == "" {
		http.Error(w, "send a model and a shape or request", http.StatusBadRequest)
		return
	}
	raw := []byte(req.Request)
	if len(raw) == 0 {
		s, ok := Shapes[req.Shape]
		if !ok {
			http.Error(w, "unknown shape "+req.Shape, http.StatusBadRequest)
			return
		}
		raw = []byte(s)
	}
	res, err := g.TryAs(r.Context(), req.Model, req.Harness, req.Role, raw)
	if err != nil {
		writeErr(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(res)
}

// ---- export and import ----

// RoutingVersion is the export format's version.
const RoutingVersion = 1

// RoutingFile is the routing setup as exported: the configured groups
// (custom ones and automatic ones' customisations), the failover setting,
// each provider's account order and the model aliases. No account, key,
// token, usage or log is in it.
type RoutingFile struct {
	Version    int               `json:"paddock_routing"`
	Exported   time.Time         `json:"exported,omitzero"`
	Groups     []config.Group    `json:"groups"`
	Failover   string            `json:"failover,omitempty"`
	Strategies map[string]string `json:"strategies,omitempty"`
	Aliases    map[string]string `json:"aliases,omitempty"`
}

// Export is the routing setup now.
func (g *Gateway) Export() RoutingFile {
	f := RoutingFile{Version: RoutingVersion, Exported: time.Now().UTC().Truncate(time.Second), Groups: []config.Group{}, Failover: g.globalFailover()}
	g.gmu.RLock()
	for _, gr := range g.groups {
		f.Groups = append(f.Groups, gr)
	}
	g.gmu.RUnlock()
	slices.SortFunc(f.Groups, func(a, b config.Group) int { return strings.Compare(a.ID, b.ID) })
	g.smu.RLock()
	if len(g.strategy) > 0 {
		f.Strategies = map[string]string{}
		for k, v := range g.strategy {
			f.Strategies[k] = v
		}
	}
	g.smu.RUnlock()
	if len(g.cfg.Aliases) > 0 {
		f.Aliases = map[string]string{}
		for k, v := range g.cfg.Aliases {
			f.Aliases[k] = v
		}
	}
	return f
}

func (g *Gateway) exportRouting(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="paddock-routing.json"`)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(g.Export())
}

// MissingRef is a ref an imported file names that this pool lacks.
type MissingRef struct {
	Ref    string   `json:"ref"`
	Groups []string `json:"groups"` // the imported groups that name it
}

// ImportPreview is what an import would do.
type ImportPreview struct {
	Added    []string     `json:"added"`
	Replaced []string     `json:"replaced"`
	Same     []string     `json:"same,omitempty"`
	Missing  []MissingRef `json:"missing,omitempty"`
	// Dropped are imported groups left with no model once the missing
	// refs are skipped.
	Dropped []string `json:"dropped,omitempty"`
	// NoAccount are candidates (model + account) whose account is not on
	// this machine: left out of their groups, the rest imported.
	NoAccount  []MissingSlot     `json:"no_account,omitempty"`
	Failover   string            `json:"failover,omitempty"` // the new setting, when it changes
	Strategies map[string]string `json:"strategies,omitempty"`
	Aliases    map[string]string `json:"aliases,omitempty"`
	Applied    bool              `json:"applied,omitempty"`
}

// MissingSlot is a group's candidate held to an account this machine
// lacks.
type MissingSlot struct {
	Group   string `json:"group"`
	Ref     string `json:"ref"`
	Account string `json:"account"`
}

// importReq is POST /paddock/routing/import.
type importReq struct {
	File RoutingFile `json:"file"`
	// Map maps a missing ref to one the pool has; "" skips it. A missing
	// ref left out of Map is skipped too.
	Map   map[string]string `json:"map"`
	Apply bool              `json:"apply"`
}

// prepare maps and validates an import: the groups as they would be
// saved, and the preview.
func (g *Gateway) prepare(req importReq) ([]config.Group, ImportPreview, error) {
	var pv ImportPreview
	f := req.File
	if f.Version != RoutingVersion {
		return nil, pv, bad("not a Paddock routing file (version %d)", f.Version)
	}
	if f.Failover != "" && f.Failover != "on" && f.Failover != "quota" && f.Failover != "off" {
		return nil, pv, bad("failover is on, quota or off")
	}
	for p, s := range f.Strategies {
		if !validStrategy(s) {
			return nil, pv, bad("strategies: %s: unknown strategy %s", p, s)
		}
	}
	ids := map[string]bool{}
	for _, gr := range f.Groups {
		if !groupID.MatchString(gr.ID) {
			return nil, pv, bad("group %q: a group's name is lowercase letters, digits and dashes", gr.ID)
		}
		if ids[gr.ID] {
			return nil, pv, bad("group %s is in the file twice", gr.ID)
		}
		ids[gr.ID] = true
	}
	missing := map[string][]string{}
	mapRef := func(id, ref string) string {
		if ref == "" || g.knownRef(ref, ids) {
			return ref
		}
		if !slices.Contains(missing[ref], id) {
			missing[ref] = append(missing[ref], id)
		}
		to := req.Map[ref]
		if to != "" && !g.knownRef(to, ids) {
			to = ""
		}
		return to
	}
	var out []config.Group
	for _, gr := range f.Groups {
		gr.Models = slices.Clone(gr.Models)
		for i, m := range gr.Models {
			gr.Models[i] = mapRef(gr.ID, m)
		}
		if gr.Tiers != nil {
			t := *gr.Tiers
			t.Light, t.Standard, t.Heavy = mapRef(gr.ID, t.Light), mapRef(gr.ID, t.Standard), mapRef(gr.ID, t.Heavy)
			gr.Tiers = &t
		}
		gr.Fallback = mapRef(gr.ID, gr.Fallback)
		if len(gr.Slots) > 0 {
			// a candidate held to an account not on this machine is
			// left out with a word, not the whole file refused
			var keep []config.GroupSlot
			for _, s := range gr.Slots {
				s.Ref, s.Account = mapRef(gr.ID, strings.TrimSpace(s.Ref)), strings.TrimSpace(s.Account)
				if s.Ref == "" {
					continue
				}
				if pid, _, _ := strings.Cut(s.Ref, "/"); s.Account != "" && !strings.HasPrefix(s.Ref, "group/") && !g.hasAccount(acctKey(pid, s.Account)) {
					pv.NoAccount = append(pv.NoAccount, MissingSlot{Group: gr.ID, Ref: s.Ref, Account: s.Account})
					continue
				}
				keep = append(keep, s)
			}
			if len(keep) == 0 {
				gr.Models = nil // every candidate left out: so is the group
			}
			gr.Slots = keep
		}
		if err := g.checkGroup(&gr, ids); err != nil {
			if es, ok := err.(errStatus); ok && strings.Contains(es.msg, "at least one model") {
				pv.Dropped = append(pv.Dropped, gr.ID)
				continue
			}
			return nil, pv, bad("group %s: %v", gr.ID, err)
		}
		cur, ok := g.configured(gr.ID)
		switch {
		case !ok:
			pv.Added = append(pv.Added, gr.ID)
		case sameGroup(cur, gr):
			pv.Same = append(pv.Same, gr.ID)
		default:
			pv.Replaced = append(pv.Replaced, gr.ID)
		}
		out = append(out, gr)
	}
	for ref, gs := range missing {
		pv.Missing = append(pv.Missing, MissingRef{Ref: ref, Groups: gs})
	}
	slices.SortFunc(pv.Missing, func(a, b MissingRef) int { return strings.Compare(a.Ref, b.Ref) })
	if f.Failover != "" && f.Failover != g.globalFailover() {
		pv.Failover = f.Failover
	}
	for p, s := range f.Strategies {
		if g.provider(p) != nil && g.providerStrategy(p) != s {
			if pv.Strategies == nil {
				pv.Strategies = map[string]string{}
			}
			pv.Strategies[p] = s
		}
	}
	for a, to := range f.Aliases {
		if g.cfg.Aliases[a] != to {
			if pv.Aliases == nil {
				pv.Aliases = map[string]string{}
			}
			pv.Aliases[a] = to
		}
	}
	return out, pv, nil
}

func sameGroup(a, b config.Group) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// undoState is the routing setup before the last import, for this run.
type undoState struct {
	mu  sync.Mutex
	was *RoutingFile
}

// Import previews req, or applies it: every part or none.
func (g *Gateway) Import(req importReq) (ImportPreview, error) {
	groups, pv, err := g.prepare(req)
	if err != nil || !req.Apply {
		return pv, err
	}
	was := g.Export()
	set := RoutingFile{Version: RoutingVersion, Groups: groups, Failover: req.File.Failover, Strategies: pv.Strategies, Aliases: pv.Aliases}
	if err := g.applyRouting(set, false); err != nil {
		_ = g.applyRouting(was, true) // put back what may have been written
		return pv, err
	}
	g.undo.mu.Lock()
	g.undo.was = &was
	g.undo.mu.Unlock()
	pv.Applied = true
	return pv, nil
}

// applyRouting writes f: its groups added to (or, whole, in place of)
// the configured ones, its failover, strategies and aliases.
func (g *Gateway) applyRouting(f RoutingFile, whole bool) error {
	err := g.saveGroups(func(gs []config.Group) ([]config.Group, error) {
		var out []config.Group
		if !whole {
			for _, gr := range gs {
				if !slices.ContainsFunc(f.Groups, func(x config.Group) bool { return x.ID == gr.ID }) {
					out = append(out, gr)
				}
			}
		}
		return append(out, f.Groups...), nil
	})
	if err != nil {
		return err
	}
	if f.Failover != "" {
		if p := SettingsPath(); p != "" {
			if err := setJSONKey(p, "failover", f.Failover); err != nil {
				return err
			}
		}
		g.failoverAll.Store(f.Failover)
	}
	if len(f.Strategies) > 0 || whole {
		g.smu.Lock()
		all := map[string]string{}
		if !whole {
			for k, v := range g.cfg.Strategies {
				all[k] = v
			}
		}
		for k, v := range f.Strategies {
			all[k] = v
		}
		g.cfg.Strategies = all
		for k := range g.strategy {
			if whole {
				delete(g.strategy, k)
			}
		}
		for k, v := range all {
			g.strategy[k] = v
		}
		g.smu.Unlock()
		if p := SettingsPath(); p != "" {
			if err := setJSONKey(p, "strategies", all); err != nil {
				return err
			}
		}
	}
	if len(f.Aliases) > 0 || whole {
		all := map[string]string{}
		if !whole {
			for k, v := range g.cfg.Aliases {
				all[k] = v
			}
		}
		for k, v := range f.Aliases {
			all[k] = v
		}
		g.cfg.Aliases = all
		if p := SettingsPath(); p != "" {
			if err := setJSONKey(p, "aliases", all); err != nil {
				return err
			}
		}
	}
	return nil
}

func (g *Gateway) importRouting(w http.ResponseWriter, r *http.Request) {
	var req importReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "not a Paddock routing file: "+err.Error(), http.StatusBadRequest)
		return
	}
	pv, err := g.Import(req)
	if err != nil {
		writeErr(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(pv)
}

// UndoImport puts back the setup before the last import of this run.
func (g *Gateway) UndoImport() error {
	g.undo.mu.Lock()
	was := g.undo.was
	g.undo.was = nil
	g.undo.mu.Unlock()
	if was == nil {
		return errStatus{http.StatusNotFound, "no import to undo"}
	}
	return g.applyRouting(*was, true)
}

func (g *Gateway) undoImport(w http.ResponseWriter, _ *http.Request) {
	if err := g.UndoImport(); err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
