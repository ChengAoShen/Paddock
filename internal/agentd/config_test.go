package agentd

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"paddock/internal/acp"
	"paddock/internal/acp/acptest"
)

// fakeWith is a manager whose fake agent runs with more environment.
func fakeWith(t *testing.T, extra map[string]string) *Manager {
	t.Helper()
	m := newManager(t)
	a, _ := m.reg.Get("fake")
	env := map[string]string{}
	for k, v := range a.Env {
		env[k] = v
	}
	for k, v := range extra {
		env[k] = v
	}
	a.Env = env
	m.reg.Add(a)
	return m
}

// ready is the data of a session's ready event.
type readyData struct {
	Model         string                `json:"model"`
	Modes         *acp.SessionModeState `json:"modes"`
	ConfigOptions []acp.ConfigOption    `json:"configOptions"`
}

func TestConfigOptions(t *testing.T) {
	m := fakeWith(t, map[string]string{acptest.OptionsEnv: "effort,fast"})
	srv := httptest.NewServer(m.Handler())
	defer srv.Close()
	api := NewRemote(strings.TrimPrefix(srv.URL, "http://"))
	ctx := context.Background()

	meta, err := m.Create(ctx, CreateRequest{Agent: "fake", Dir: t.TempDir(), Effort: "high"})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := m.Events(ctx, meta.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	var rd readyData
	e := nextEvent(t, ch, isKind(EventReady))
	if err := json.Unmarshal(e.Data, &rd); err != nil {
		t.Fatal(err)
	}
	byID := func(list []acp.ConfigOption) map[string]acp.ConfigOption {
		out := map[string]acp.ConfigOption{}
		for _, o := range list {
			out[o.ID] = o
		}
		return out
	}
	got := byID(rd.ConfigOptions)
	if len(got) != 3 || got["effort"].Category != "thought_level" || got["effort"].Current() != "high" || len(got["effort"].Options) != 3 {
		t.Fatalf("ready's options (the default effort set): %+v", rd.ConfigOptions)
	}
	// The client advertises boolean options, so the fake sends one.
	if got["fast"].Type != "boolean" || got["fast"].On() {
		t.Fatalf("fast = %+v", got["fast"])
	}
	nextEvent(t, ch, func(e Event) bool { return e.Kind == EventStatus && strings.Contains(string(e.Data), StatusIdle) })

	// The route: a boolean, then the model (the session's Meta follows).
	var out Meta
	if err := api.Do(ctx, "POST", "/v1/sessions/"+meta.ID+"/config", ConfigSetRequest{ID: "fast", Value: true}, &out); err != nil {
		t.Fatal(err)
	}
	var ev ConfigEvent
	e = nextEvent(t, ch, isKind(EventConfig))
	_ = json.Unmarshal(e.Data, &ev)
	if !byID(ev.ConfigOptions)["fast"].On() {
		t.Fatalf("config event after fast=true: %s", e.Data)
	}
	if err := api.Do(ctx, "POST", "/v1/sessions/"+meta.ID+"/config", ConfigSetRequest{ID: "model", Value: "fake-large"}, &out); err != nil {
		t.Fatal(err)
	}
	if out.Model != "fake-large" {
		t.Fatalf("meta.Model = %q", out.Model)
	}
	e = nextEvent(t, ch, isKind(EventConfig))
	ev = ConfigEvent{}
	_ = json.Unmarshal(e.Data, &ev)
	if ev.Model != "fake-large" || byID(ev.ConfigOptions)["model"].Current() != "fake-large" {
		t.Fatalf("config event after the model: %s", e.Data)
	}
	if err := api.Do(ctx, "POST", "/v1/sessions/"+meta.ID+"/config", ConfigSetRequest{ID: "effort", Value: "low"}, &out); err != nil || out.Effort != "low" {
		t.Fatalf("effort: %v %+v", err, out.Effort)
	}
	// What cannot be set says so.
	if err := api.Do(ctx, "POST", "/v1/sessions/"+meta.ID+"/config", ConfigSetRequest{ID: "nope", Value: "x"}, nil); err == nil || !strings.Contains(err.Error(), "no setting") {
		t.Fatalf("unknown option: %v", err)
	}
	if err := api.Do(ctx, "POST", "/v1/sessions/"+meta.ID+"/config", ConfigSetRequest{ID: "fast", Value: "maybe"}, nil); err == nil {
		t.Fatal("a boolean took a word")
	}
	if err := api.Do(ctx, "POST", "/v1/sessions/nosuch/config", ConfigSetRequest{ID: "fast", Value: true}, nil); err == nil {
		t.Fatal("an unknown session took a setting")
	}

	// What the agent reported is kept for the defaults editor, without a
	// session's current values.
	r, ok := m.Reported("fake", "")
	if !ok || len(r.ConfigOptions) != 3 || len(r.Modes) != 2 || len(r.Models) != 2 || r.ConfigOptions[1].CurrentValue != nil {
		t.Fatalf("reported = %+v %v", r, ok)
	}
	for _, a := range m.Agents() {
		if a.ID == "fake" && (a.Reported == nil || len(a.Reported.ConfigOptions) != 3) {
			t.Fatalf("agents' reported = %+v", a.Reported)
		}
	}
}

// An agent whose planning is a config option (Codex's collaboration mode)
// gets it set with the plan mode, and unset with any other.
func TestPlanOption(t *testing.T) {
	m := fakeWith(t, map[string]string{acptest.OptionsEnv: "collab", acptest.ModesEnv: "read-only,workspace-write"})
	a, _ := m.reg.Get("fake")
	a.Modes = &ModeMap{Ask: []string{"read-only"}, Edit: []string{"workspace-write"}, Plan: []string{"read-only"},
		PlanOption: &PlanOption{ID: "collaboration_mode", On: "plan", Off: "default"}}
	m.reg.Add(a)
	ctx := context.Background()
	meta, err := m.Create(ctx, CreateRequest{Agent: "fake", Dir: t.TempDir(), Mode: "plan"})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := m.Events(ctx, meta.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	var rd readyData
	_ = json.Unmarshal(nextEvent(t, ch, isKind(EventReady)).Data, &rd)
	if len(rd.ConfigOptions) != 2 || rd.ConfigOptions[1].Current() != "plan" {
		t.Fatalf("a session started in plan: %+v", rd.ConfigOptions)
	}
	nextEvent(t, ch, func(e Event) bool { return e.Kind == EventStatus && strings.Contains(string(e.Data), StatusIdle) })
	if _, err := m.SetMode(ctx, meta.ID, ModeSetRequest{Mode: "ask"}); err != nil {
		t.Fatal(err)
	}
	var ev ConfigEvent
	_ = json.Unmarshal(nextEvent(t, ch, isKind(EventConfig)).Data, &ev)
	if len(ev.ConfigOptions) != 2 || ev.ConfigOptions[1].Current() != "default" {
		t.Fatalf("after leaving plan: %+v", ev.ConfigOptions)
	}
	if _, err := m.SetMode(ctx, meta.ID, ModeSetRequest{Mode: "plan"}); err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal(nextEvent(t, ch, isKind(EventConfig)).Data, &ev)
	if ev.ConfigOptions[1].Current() != "plan" {
		t.Fatalf("back in plan: %+v", ev.ConfigOptions)
	}
}
