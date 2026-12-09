package modelinfo

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestClaudeWindow(t *testing.T) {
	for model, want := range map[string]int{
		"claude-opus-5-5":        1000000, // natively 1M
		"claude/claude-opus-5-5": 1000000,
		"claude-sonnet-5":        1000000,
		"claude-opus-4-6":        200000,
		"claude-opus-4-6[1m]":    1000000,
		"claude-haiku-4-5":       200000,
		"claude-opus-4-1":        200000,
		"claude-3-7-sonnet-old":  200000,
	} {
		if got := Of("claude", model).Window; got != want {
			t.Errorf("%s: %d, want %d", model, got, want)
		}
	}
}

func TestOf(t *testing.T) {
	for _, c := range []struct {
		kind, model string
		want        Info
	}{
		{"claude", "claude-opus-4-1", Info{Window: 200000, MaxOutput: 32000, Efforts: ClaudeEfforts, Images: true}},
		{"claude", "claude-opus-5-5", Info{Window: 1000000, Efforts: ClaudeEfforts, Images: true}},
		// another vendor's Claude: the window and reply, not Claude Code's efforts
		{"copilot", "claude-sonnet-4-5", Info{Window: 200000, MaxOutput: 64000, Images: true}},
		{"google", "gemini-3.1-pro-low", Info{Window: 1048576, MaxOutput: 65536, Images: true}},
		{"google", "gemini-2.0-flash", Info{Window: 1048576, MaxOutput: 8192, Images: true}},
		{"google", "gpt-oss-120b-medium", Info{Window: 131072, Efforts: []string{"low", "medium", "high"}}},
		{"codex", "gpt-6-luna", Info{}}, // the provider's own listing says
		{"key", "deepseek-chat", Info{}},
		{"key", "claude-3-7-sonnet-old", Info{Window: 200000, Images: true}},
	} {
		got := Of(c.kind, c.model)
		if got.Window != c.want.Window || got.MaxOutput != c.want.MaxOutput || !slices.Equal(got.Efforts, c.want.Efforts) || got.Images != c.want.Images {
			t.Errorf("%s %s: %+v, want %+v", c.kind, c.model, got, c.want)
		}
	}
}

func TestGroup(t *testing.T) {
	a := Info{Window: 1000000, MaxOutput: 64000, Efforts: []string{"low", "medium", "high", "max"}, Images: true}
	b := Info{Window: 272000, MaxOutput: 128000, Efforts: []string{"low", "medium", "high", "xhigh"}, Images: true}
	g := Group([]Info{a, b})
	if g.Window != 272000 || g.MaxOutput != 64000 || !slices.Equal(g.Efforts, []string{"low", "medium", "high"}) || !g.Images {
		t.Errorf("group: %+v", g)
	}
	if !slices.Equal(a.Efforts, []string{"low", "medium", "high", "max"}) {
		t.Errorf("a member's efforts were changed: %v", a.Efforts)
	}
	// a member of unknown window counts as Unknown; one of unknown reply
	// limit or no efforts leaves the group without them
	g = Group([]Info{a, {}})
	if g.Window != Unknown || g.MaxOutput != 0 || g.Efforts != nil || g.Images {
		t.Errorf("group with an unknown member: %+v", g)
	}
	if g := Group(nil); g.Window != 0 {
		t.Errorf("empty group: %+v", g)
	}
}

func TestFetchFind(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": []any{
			map[string]any{"id": "claude/claude-opus-4-6", "context_window": 200000, "reasoning_efforts": []string{"low"}},
			map[string]any{"id": "claude/claude-opus-4-6[1m]", "context_window": 1000000},
			map[string]any{"id": "group/auto", "context_window": 128000, "members": []string{"claude/claude-opus-4-6"}},
		}})
	}))
	defer srv.Close()
	list, err := Fetch(context.Background(), srv.URL+"/")
	if err != nil || len(list) != 3 || list[2].Members[0] != "claude/claude-opus-4-6" {
		t.Fatalf("Fetch: %v %+v", err, list)
	}
	for model, want := range map[string]int{"claude/claude-opus-4-6": 200000, "claude/claude-opus-4-6[1m]": 1000000, "group/auto[1m]": 128000} {
		if in, ok := Find(list, model); !ok || in.Window != want {
			t.Errorf("Find %s: %+v %v, want %d", model, in, ok, want)
		}
	}
	if _, ok := Find(list, "x/y"); ok {
		t.Error("Find found a model not listed")
	}
}
