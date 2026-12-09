package gateway

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"paddock/internal/config"
)

type listed struct {
	ID      string   `json:"id"`
	Window  int      `json:"context_window"`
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
	// A key provider's model: no window Paddock knows.
	if w := l["big/claude-opus-5-5"].Window; w != 0 {
		t.Errorf("key provider's window %d", w)
	}

	// A tiered group whose tiers name one model each: those, and an empty
	// tier routes to the group's own (here: standard's) model.
	_, gw = newGateway(t, &config.Config{Providers: tierCfg(t).Providers, Sticky: new(bool),
		Groups: []config.Group{{ID: "pair", Tiers: &config.Tiers{Light: "small/m", Standard: "mid/m"}}}})
	if got := listModelsOf(t, gw.URL)["group/pair"].Members; !slices.Equal(got, []string{"small/m", "mid/m"}) {
		t.Errorf("tiered members %v", got)
	}
}
