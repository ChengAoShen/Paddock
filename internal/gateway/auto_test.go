package gateway

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"paddock/internal/config"
)

// downEcho is keyEcho, but the keys in down answer 500.
func downEcho(down *sync.Map) http.HandlerFunc {
	echo := keyEcho(nil)
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := down.Load(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")); ok {
			w.WriteHeader(500)
			io.WriteString(w, `{"error":{"message":"boom"}}`)
			return
		}
		echo(w, r)
	}
}

// vendors is a pool of three providers, each one model and key: "mid"
// (claude-sonnet-5) listed first, then "big" (claude-opus-5-5) and
// "small" (claude-haiku-5), so config order is not the ranking.
func vendors(t *testing.T, down *sync.Map) *config.Config {
	if down == nil {
		down = &sync.Map{}
	}
	up := httptest.NewServer(downEcho(down))
	t.Cleanup(up.Close)
	prov := func(id, model string) config.Provider {
		return config.Provider{ID: id, Kind: "openai-chat", BaseURL: up.URL, Keys: []string{"key-" + id}, Models: []string{model}}
	}
	return &config.Config{Providers: []config.Provider{prov("mid", "claude-sonnet-5"), prov("big", "claude-opus-5-5"), prov("small", "claude-haiku-5")},
		Sticky: new(bool)}
}

func TestAutomaticGroupsFromModels(t *testing.T) {
	if got := automatic(nil); got != nil {
		t.Fatalf("no models: %v", got)
	}
	one := []string{"claude/claude-sonnet-5", "claude/claude-opus-5-5", "claude/claude-haiku-5", "claude/claude-opus-4-1"}
	a := automatic(one)
	check := func(name string, got, want []string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
	check("best", a[BestGroup].Models, []string{"claude/claude-opus-5-5", "claude/claude-opus-4-1", "claude/claude-sonnet-5", "claude/claude-haiku-5"})
	check("fast", a[FastGroup].Models, []string{"claude/claude-haiku-5", "claude/claude-sonnet-5", "claude/claude-opus-4-1", "claude/claude-opus-5-5"})
	check("balanced", a[BalancedGroup].Models[:2], []string{"claude/claude-sonnet-5", "claude/claude-opus-5-5"})
	if tr := a[AutoGroup].Tiers; tr == nil || *tr != AutoTiers() {
		t.Errorf("auto tiers: %+v", tr)
	}

	// Several vendors: the same model on two providers ranks as one.
	several := append(one, "codex/gpt-6.2-sol", "codex/gpt-6.2-mini", "keys/claude-opus-5-5")
	a = automatic(several)
	check("best of several", a[BestGroup].Models[:3], []string{"claude/claude-opus-5-5", "keys/claude-opus-5-5", "claude/claude-opus-4-1"})
	check("balanced of several", a[BalancedGroup].Models[:2], []string{"codex/gpt-6.2-sol", "claude/claude-sonnet-5"})

	// A model gone: the ranking moves up.
	gone := slices.DeleteFunc(slices.Clone(several), func(r string) bool { return strings.Contains(r, "opus-5-5") })
	a = automatic(gone)
	check("best without opus 5.5", a[BestGroup].Models[:1], []string{"claude/claude-opus-4-1"})

	// One model only: every group is it.
	a = automatic([]string{"codex/gpt-6.2-sol"})
	for _, id := range []string{BestGroup, BalancedGroup, FastGroup} {
		check(id+" of one", a[id].Models, []string{"codex/gpt-6.2-sol"})
	}
}

func TestPoolModelsSkipsNonChatAndAccountless(t *testing.T) {
	cfg := vendors(t, nil)
	cfg.Providers[0].Models = append(cfg.Providers[0].Models, "text-embedding-3-large")
	g, _ := newGateway(t, cfg)
	for _, r := range g.poolModels(t.Context()) {
		if strings.Contains(r, "embedding") {
			t.Errorf("non-chat model %s", r)
		}
	}
	empty, _ := newGateway(t, &config.Config{})
	if gs := empty.groupStatus(); len(gs) != 0 {
		t.Errorf("no accounts, groups %+v", gs)
	}
}

func TestAutoGroupRoutesByTier(t *testing.T) {
	g, gw := newGateway(t, vendors(t, nil))
	cases := []struct{ msgs, key, tier, says string }{
		{`[{"role":"user","content":"rename foo to bar"}]`, "key-small", TierLight, "light: "},
		{`[{"role":"user","content":"` + standardAsk + `"}]`, "key-mid", TierStandard, "standard: "},
		{`[{"role":"user","content":"Refactor the scheduler architecture and explain why it deadlocks. ` + strings.Repeat("Context line. ", 150) + `"}]`, "key-big", TierHeavy, "heavy: "},
	}
	for _, c := range cases {
		if got := ask(t, gw.URL, "group/auto", nil, c.msgs); got != c.key {
			t.Errorf("%s: served by %s, want %s", c.tier, got, c.key)
		}
		e := g.Routes()[0]
		if e.Tier != c.tier || !strings.HasPrefix(e.Decision, c.says) || !strings.Contains(e.Decision, "→ ") || !strings.Contains(e.Decision, " on ") {
			t.Errorf("%s: entry %+v", c.tier, e)
		}
	}
	if d := g.Routes()[0].Decision; !strings.Contains(d, "→ claude-opus-5-5 on ") || !strings.Contains(d, "renews soonest") {
		t.Errorf("heavy decision: %q", d)
	}
	// Listed to agents, the automatic ones first.
	st := g.Snapshot()
	var ids []string
	for _, gs := range st.Groups {
		ids = append(ids, gs.ID)
		if !gs.Automatic || gs.Customised {
			t.Errorf("%s: %+v", gs.ID, gs)
		}
	}
	if !slices.Equal(ids, AutomaticGroups) {
		t.Errorf("groups %v", ids)
	}
	if p := st.Groups[0].Picks; p[TierHeavy] != "big/claude-opus-5-5" || p[TierLight] != "small/claude-haiku-5" || p[TierStandard] != "mid/claude-sonnet-5" {
		t.Errorf("auto picks %v", p)
	}
}

func TestBestFailsOverDownTheRanking(t *testing.T) {
	down := &sync.Map{}
	g, gw := newGateway(t, vendors(t, down))
	// mid is first in config order; the ranking still puts big first.
	if got := ask(t, gw.URL, "group/best", nil, hi); got != "key-big" {
		t.Fatalf("best: %s", got)
	}
	if d := g.Routes()[0].Decision; !strings.HasPrefix(d, "strongest available → claude-opus-5-5") {
		t.Errorf("decision %q", d)
	}
	down.Store("key-big", true)
	if got := ask(t, gw.URL, "group/best", nil, hi); got != "key-mid" {
		t.Fatalf("best with big down: %s", got)
	}
	e := g.Routes()[0]
	if !strings.Contains(e.Decision, "→ claude-sonnet-5") || !strings.Contains(e.Decision, "claude-opus-5-5 was used up or failing") {
		t.Errorf("failover decision %q", e.Decision)
	}
	// The refusal is in the flow, beside the answer.
	var refused, served bool
	for _, fe := range g.FlowNow().Windows["5m"] {
		refused = refused || (fe.Refused && fe.Provider == "big" && fe.Reason == "error 500")
		served = served || (!fe.Refused && fe.Provider == "mid" && fe.Group == "best")
	}
	if !refused || !served {
		t.Errorf("flow %+v", g.FlowNow().Windows["5m"])
	}
	if got := ask(t, gw.URL, "group/fast", nil, hi); got != "key-small" {
		t.Errorf("fast: %s", got)
	}
}

func do(t *testing.T, method, url, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func settingsFile(t *testing.T, body string) string {
	path := filepath.Join(t.TempDir(), "gateway.json")
	os.WriteFile(path, []byte(body), 0o600)
	old := SettingsPath
	SettingsPath = func() string { return path }
	t.Cleanup(func() { SettingsPath = old })
	return path
}

func TestPinAndResetAutomaticGroups(t *testing.T) {
	path := settingsFile(t, `{"listen":"127.0.0.1:9"}`)
	g, gw := newGateway(t, vendors(t, nil))
	if c, b := do(t, "PUT", gw.URL+"/paddock/groups/best", `{"auto":true,"models":["small/claude-haiku-5"]}`); c != 200 {
		t.Fatalf("pin: %d %s", c, b)
	}
	if got := ask(t, gw.URL, "group/best", nil, hi); got != "key-small" {
		t.Errorf("pinned best: %s", got)
	}
	gr, _ := g.group(BestGroup)
	if !slices.Equal(gr.Models[:2], []string{"small/claude-haiku-5", "big/claude-opus-5-5"}) {
		t.Errorf("pinned best keeps the ranking behind: %v", gr.Models)
	}
	if st := g.groupStatus(); !st[1].Customised || !st[1].Automatic {
		t.Errorf("status %+v", st[1])
	}
	// Pin auto's heavy tier; the others stay automatic.
	tiers := `{"group":"auto","tiers":{"light":"group/fast","standard":"group/balanced","heavy":"mid/claude-sonnet-5"}}`
	if c, _ := do(t, "PUT", gw.URL+"/paddock/settings", tiers); c != 200 {
		t.Fatal(c)
	}
	heavy := `[{"role":"user","content":"Refactor the scheduler architecture and explain why it deadlocks. ` + strings.Repeat("Context line. ", 150) + `"}]`
	if got := ask(t, gw.URL, "group/auto", nil, heavy); got != "key-mid" {
		t.Errorf("pinned heavy: %s", got)
	}
	if got := ask(t, gw.URL, "group/auto", nil, `[{"role":"user","content":"rename foo to bar"}]`); got != "key-small" {
		t.Errorf("light stays automatic: %s", got)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), `"heavy": "mid/claude-sonnet-5"`) || !strings.Contains(string(b), `"auto": true`) {
		t.Fatalf("file %s", b)
	}
	// Reset both.
	for _, id := range []string{"best", "auto"} {
		if c, _ := do(t, "DELETE", gw.URL+"/paddock/groups/"+id, ""); c != http.StatusNoContent {
			t.Fatalf("reset %s: %d", id, c)
		}
	}
	if got := ask(t, gw.URL, "group/best", nil, hi); got != "key-big" {
		t.Errorf("reset best: %s", got)
	}
	if got := ask(t, gw.URL, "group/auto", nil, heavy); got != "key-big" {
		t.Errorf("reset auto heavy: %s", got)
	}
	b, _ = os.ReadFile(path)
	if strings.Contains(string(b), `"best"`) || strings.Contains(string(b), `"heavy"`) || !strings.Contains(string(b), `"listen"`) {
		t.Fatalf("file after reset %s", b)
	}
}

func TestGroupCRUDValidation(t *testing.T) {
	settingsFile(t, `{}`)
	g, gw := newGateway(t, vendors(t, nil))
	cases := []struct {
		id, q, body string
		code        int
	}{
		{"Bad_Name", "?new=1", `{"models":["mid/claude-sonnet-5"]}`, 400},
		{"best", "?new=1", `{"models":["mid/claude-sonnet-5"]}`, 400},
		{"coding", "?new=1", `{"models":[]}`, 400},
		{"coding", "?new=1", `{"models":["nowhere/x"]}`, 400},
		{"coding", "?new=1", `{"models":["group/coding"]}`, 400},
		{"coding", "?new=1", `{"models":["mid/claude-sonnet-5"],"strategy":"fastest"}`, 400},
		{"coding", "?new=1", `{"models":["mid/claude-sonnet-5","big/claude-opus-5-5"],"strategy":"order"}`, 200},
		{"coding", "?new=1", `{"models":["mid/claude-sonnet-5"]}`, 409},
		{"coding", "", `{"models":["big/claude-opus-5-5"],"strategy":"order","fallback":"group/fast"}`, 200},
		{"review", "?new=1", `{"tiers":{"light":"group/fast","heavy":"group/coding"}}`, 200},
	}
	for _, c := range cases {
		if code, b := do(t, "PUT", gw.URL+"/paddock/groups/"+c.id+c.q, c.body); code != c.code {
			t.Errorf("PUT %s%s %s: %d %s, want %d", c.id, c.q, c.body, code, b, c.code)
		}
	}
	if gr, _ := g.configured("coding"); gr.Fallback != "group/fast" || gr.Models[0] != "big/claude-opus-5-5" {
		t.Errorf("edited: %+v", gr)
	}
	// coding is in use by review: refused, then forced.
	code, b := do(t, "DELETE", gw.URL+"/paddock/groups/coding", "")
	if code != http.StatusConflict || !strings.Contains(b, "group/review") {
		t.Errorf("delete in use: %d %s", code, b)
	}
	if code, _ := do(t, "DELETE", gw.URL+"/paddock/groups/coding?force=1", ""); code != http.StatusNoContent {
		t.Errorf("forced delete: %d", code)
	}
	if code, _ := do(t, "DELETE", gw.URL+"/paddock/groups/nope", ""); code != http.StatusNotFound {
		t.Errorf("delete missing: %d", code)
	}
}

func TestFallbackComesAfterMembers(t *testing.T) {
	down := &sync.Map{}
	cfg := vendors(t, down)
	// The fallback's provider (mid) is first in config order: smart
	// alone would try it first.
	cfg.Groups = []config.Group{{ID: "g", Models: []string{"big/claude-opus-5-5"}, Fallback: "mid/claude-sonnet-5"}}
	_, gw := newGateway(t, cfg)
	if got := ask(t, gw.URL, "group/g", nil, hi); got != "key-big" {
		t.Errorf("member first: %s", got)
	}
	down.Store("key-big", true)
	if got := ask(t, gw.URL, "group/g", nil, hi); got != "key-mid" {
		t.Errorf("fallback: %s", got)
	}
}

func TestTryRoutesNothing(t *testing.T) {
	g, gw := newGateway(t, vendors(t, nil))
	code, b := do(t, "POST", gw.URL+"/paddock/route/try", `{"model":"group/auto","shape":"heavy"}`)
	if code != 200 {
		t.Fatalf("%d %s", code, b)
	}
	var res TryResult
	json.Unmarshal([]byte(b), &res)
	if res.Tier != TierHeavy || res.RoutedAs != "group/best" || len(res.Seats) != 3 || res.Seats[0].Provider != "big" ||
		!strings.HasPrefix(res.Decision, "heavy: ") {
		t.Errorf("heavy: %+v", res)
	}
	for shape, tier := range map[string]string{"short": TierLight, "tools": TierStandard} {
		res, err := g.Try(t.Context(), "group/auto", []byte(Shapes[shape]))
		if err != nil || res.Tier != tier {
			t.Errorf("%s: %+v %v", shape, res, err)
		}
	}
	if len(g.Routes()) != 0 || len(g.FlowNow().Windows["today"]) != 0 {
		t.Error("the dry run was logged")
	}
	for _, p := range g.Providers() {
		if p.Accounts()[0].State.Snapshot().Requests != 0 {
			t.Error("the dry run counted a request")
		}
	}
	if code, _ := do(t, "POST", gw.URL+"/paddock/route/try", `{"model":"group/auto","shape":"odd"}`); code != 400 {
		t.Errorf("unknown shape: %d", code)
	}
}

func TestExportHasNoSecretsAndRoundTrips(t *testing.T) {
	settingsFile(t, `{}`)
	cfg := vendors(t, nil)
	cfg.Providers[0].Keys = []string{"sk-very-secret-1"}
	cfg.Aliases = map[string]string{"claude-opus-5-5": "group/auto"}
	cfg.Groups = []config.Group{{ID: "coding", Models: []string{"mid/claude-sonnet-5"}, Strategy: "pace"},
		{ID: "best", Models: []string{"small/claude-haiku-5"}, Auto: true}}
	g, gw := newGateway(t, cfg)
	ask(t, gw.URL, "group/coding", nil, hi) // usage and log exist
	code, b := do(t, "GET", gw.URL+"/paddock/routing/export", "")
	if code != 200 {
		t.Fatal(code)
	}
	for _, no := range []string{"sk-very-secret", "key-", "providers", "accounts", "tokens", "requests", "cost", "label"} {
		if strings.Contains(strings.ToLower(b), no) {
			t.Errorf("export has %q: %s", no, b)
		}
	}
	var f RoutingFile
	if err := json.Unmarshal([]byte(b), &f); err != nil || f.Version != RoutingVersion || len(f.Groups) != 2 {
		t.Fatalf("export %s", b)
	}
	// Into a fresh gateway of the same pool: the same setup.
	settingsFile(t, `{}`)
	g2, gw2 := newGateway(t, vendors(t, nil))
	body, _ := json.Marshal(map[string]any{"file": f, "apply": true})
	if code, b := do(t, "POST", gw2.URL+"/paddock/routing/import", string(body)); code != 200 {
		t.Fatalf("import: %d %s", code, b)
	}
	a, c := g.Export(), g2.Export()
	a.Exported, c.Exported = c.Exported, a.Exported
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(c)
	if !bytes.Equal(x, y) {
		t.Errorf("round trip:\n%s\n%s", x, y)
	}
}

func TestImportPreviewMapAtomicUndo(t *testing.T) {
	path := settingsFile(t, `{"groups":[{"id":"coding","models":["mid/claude-sonnet-5"]}]}`)
	cfg := vendors(t, nil)
	cfg.Groups = []config.Group{{ID: "coding", Models: []string{"mid/claude-sonnet-5"}}}
	g, _ := newGateway(t, cfg)
	file := RoutingFile{Version: 1, Failover: "quota", Groups: []config.Group{
		{ID: "coding", Models: []string{"big/claude-opus-5-5"}},
		{ID: "docs", Models: []string{"gone/model-x", "small/claude-haiku-5"}},
		{ID: "orphan", Models: []string{"gone/model-y"}},
	}}
	pv, err := g.Import(importReq{File: file})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(pv.Added, []string{"docs"}) || !slices.Equal(pv.Replaced, []string{"coding"}) || len(pv.Missing) != 2 ||
		!slices.Equal(pv.Dropped, []string{"orphan"}) || pv.Failover != "quota" || pv.Applied {
		t.Errorf("preview %+v", pv)
	}
	if gr, _ := g.configured("coding"); gr.Models[0] != "mid/claude-sonnet-5" {
		t.Error("a preview changed something")
	}
	// Invalid: nothing applied.
	badFile := file
	badFile.Groups = append(slices.Clone(file.Groups), config.Group{ID: "x", Models: []string{"mid/claude-sonnet-5"}, Strategy: "fastest"})
	before, _ := os.ReadFile(path)
	if _, err := g.Import(importReq{File: badFile, Apply: true}); err == nil {
		t.Error("bad strategy accepted")
	}
	if _, err := g.Import(importReq{File: RoutingFile{Version: 9}, Apply: true}); err == nil {
		t.Error("bad version accepted")
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) || g.globalFailover() == "quota" {
		t.Errorf("a failed import changed the setup: %s", after)
	}
	// Mapped and applied.
	pv, err = g.Import(importReq{File: file, Map: map[string]string{"gone/model-x": "mid/claude-sonnet-5", "gone/model-y": "big/claude-opus-5-5"}, Apply: true})
	if err != nil || !pv.Applied {
		t.Fatalf("%+v %v", pv, err)
	}
	if gr, _ := g.configured("docs"); !slices.Equal(gr.Models, []string{"mid/claude-sonnet-5", "small/claude-haiku-5"}) {
		t.Errorf("mapped docs %+v", gr)
	}
	if gr, _ := g.configured("orphan"); !slices.Equal(gr.Models, []string{"big/claude-opus-5-5"}) {
		t.Errorf("mapped orphan %+v", gr)
	}
	if g.globalFailover() != "quota" {
		t.Error("failover not imported")
	}
	// Undo: back as it was.
	if err := g.UndoImport(); err != nil {
		t.Fatal(err)
	}
	if _, ok := g.configured("docs"); ok {
		t.Error("undo kept docs")
	}
	if gr, _ := g.configured("coding"); gr.Models[0] != "mid/claude-sonnet-5" {
		t.Errorf("undo coding %+v", gr)
	}
	if g.globalFailover() == "quota" {
		t.Error("undo kept failover")
	}
	if err := g.UndoImport(); err == nil {
		t.Error("undid twice")
	}
}
