package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"paddock/internal/config"
	"paddock/internal/modelinfo"
)

type listed struct {
	ID      string   `json:"id"`
	Window  int      `json:"context_window"`
	Efforts []string `json:"reasoning_efforts"`
	Members []string `json:"members"`
}

func listModelsOf(t *testing.T, url string) map[string]listed {
	t.Helper()
	code, body := do(t, http.MethodGet, url+"/v1/models", "")
	if code != 200 {
		t.Fatalf("/v1/models: %d %s", code, body)
	}
	var l struct {
		Data []listed `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &l); err != nil {
		t.Fatal(err)
	}
	out := map[string]listed{}
	for _, m := range l.Data {
		out[m.ID] = m
	}
	return out
}

// The list names the automatic groups with the models each can route to
// now (group/auto: those of all three tiers), which Codex's catalog takes
// a group's window from.
func TestModelsListGroupMembers(t *testing.T) {
	_, gw := newGateway(t, vendors(t, nil))
	l := listModelsOf(t, gw.URL)
	all := []string{"big/claude-opus-5-5", "mid/claude-sonnet-5", "small/claude-haiku-5"}
	for _, id := range AutomaticGroups {
		m, ok := l["group/"+id]
		if !ok {
			t.Fatalf("group/%s not listed: %v", id, l)
		}
		got := slices.Sorted(slices.Values(m.Members))
		if !slices.Equal(got, all) {
			t.Errorf("group/%s members %v, want %v", id, got, all)
		}
	}
	// A key provider's Claude model: the window modelinfo knows by its
	// name, without Claude Code's efforts; a group the smallest window of
	// its members.
	if m := l["big/claude-opus-5-5"]; m.Window != 1000000 || len(m.Efforts) != 0 {
		t.Errorf("key provider's claude-opus-5-5: %+v", m)
	}
	if m := l["small/claude-haiku-5"]; m.Window != 200000 {
		t.Errorf("claude-haiku-5: %+v", m)
	}
	if w := l["group/auto"].Window; w != 200000 {
		t.Errorf("group/auto window %d, want its smallest member's", w)
	}

	// A tiered group whose tiers name one model each: those, and an empty
	// tier routes to the group's own (here: standard's) model.
	_, gw = newGateway(t, &config.Config{Providers: tierCfg(t).Providers, Sticky: new(bool),
		Groups: []config.Group{{ID: "pair", Tiers: &config.Tiers{Light: "small/m", Standard: "mid/m"}}}})
	if got := listModelsOf(t, gw.URL)["group/pair"].Members; !slices.Equal(got, []string{"small/m", "mid/m"}) {
		t.Errorf("tiered members %v", got)
	}
}

// A vendor's own /models that reports windows (context_length) is what
// the list says, before modelinfo's tables; a group of its models takes
// the smallest, a member of unknown window counting as modelinfo.Unknown.
func TestModelsListVendorWindows(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":[{"id":"kimi-k3","context_length":262144},{"id":"claude-sonnet-4-5","context_length":128000},{"id":"plain"}]}`))
	}))
	t.Cleanup(up.Close)
	_, gw := newGateway(t, &config.Config{Sticky: new(bool),
		Providers: []config.Provider{{ID: "v", Kind: "openai-chat", BaseURL: up.URL, Keys: []string{"k"}}},
		Groups:    []config.Group{{ID: "two", Models: []string{"v/kimi-k3", "v/plain"}}}})
	l := listModelsOf(t, gw.URL)
	for id, want := range map[string]int{"v/kimi-k3": 262144, "v/claude-sonnet-4-5": 128000, "v/plain": 0, "group/two": modelinfo.Unknown} {
		if got := l[id].Window; got != want {
			t.Errorf("%s: window %d, want %d", id, got, want)
		}
	}
}
