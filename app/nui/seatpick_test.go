package nui_test

import (
	"context"
	"strings"
	"testing"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// seatWS is a workspace of three programs: Claude Code and Codex, which
// run any of the pool's models, and Kimi, which runs only its own.
func seatWS() *client.Workspace {
	return &client.Workspace{
		Programs: []client.Program{
			{ID: "claude", Name: "Claude Code", Icon: "claudecode", Installed: true},
			{ID: "codex", Name: "Codex", Icon: "codex", Installed: true, Reported: &client.AgentReported{Models: []client.ModelOption{{Value: "gpt-6.2-sol"}}}},
			{ID: "kimi", Name: "Kimi CLI", Icon: "kimi", Installed: true},
			{ID: "qwen", Name: "Qwen Code", Icon: "qwen"}, // not installed
		},
		Models: []client.ModelInfo{
			{ID: "claude/claude-opus-5-5", Icon: "claudecode"},
			{ID: "codex/gpt-6-luna", Icon: "codex"},
		},
		Defaults: map[string]client.AgentDefault{"kimi": {Model: "kimi-k3"}},
	}
}

var claudeRows = []client.ModelOption{{Value: "default", Name: "Default"}, {Value: "opus", Name: "Opus 5.5"}, {Value: "sonnet", Name: "Sonnet 5.5"}}

func find(t *testing.T, ms []nui.SeatModel, id string) nui.SeatModel {
	t.Helper()
	for _, m := range ms {
		if m.ID == id {
			return m
		}
	}
	t.Fatalf("no %s in %+v", id, ms)
	return nui.SeatModel{}
}

// A model the program runs in place is set in place; one it runs only
// in a new session is a hand-off on the same program; one only another
// program runs is listed after, under "Needs another program", and
// changes both; a program alone keeps the model when it runs it, else
// falls to its default and says so.
func TestSeatDecisions(t *testing.T) {
	w := seatWS()
	claude := nui.Seat{Agent: client.Agent{ID: "s1", Program: "claude", Icon: "claudecode", Model: "opus", Status: client.StatusIdle}, Own: claudeRows}

	// Model only, in place.
	if ch := nui.SeatPickModel(claude, find(t, nui.SeatModels(w, claude), "sonnet")); ch.Action != nui.SeatSet || ch.Model != "sonnet" || ch.Program != "claude" {
		t.Errorf("sonnet: %+v", ch)
	}
	// The model it has: nothing.
	if ch := nui.SeatPickModel(claude, find(t, nui.SeatModels(w, claude), "opus")); ch.Action != nui.SeatNothing {
		t.Errorf("opus again: %+v", ch)
	}

	// Model only: Codex through the pool runs any of the pool's models in
	// place (Paddock's driver).
	codex := nui.Seat{Agent: client.Agent{ID: "s2", Program: "codex", Icon: "codex", Model: "gpt-6.2-sol", Status: client.StatusIdle},
		Own: []client.ModelOption{{Value: "gpt-6.2-sol"}}}
	m := find(t, nui.SeatModels(w, codex), "claude/claude-opus-5-5")
	if m.Other || m.Fresh || m.Program != "codex" {
		t.Errorf("codex's pool row: %+v", m)
	}
	if ch := nui.SeatPickModel(codex, m); ch.Action != nui.SeatSet || ch.Program != "codex" {
		t.Errorf("codex to opus: %+v", ch)
	}
	// Model only, a new session of the same program: a Codex held to its
	// own accounts runs a pool model of another vendor in a new one.
	held := codex
	held.Agent.Only = "codex"
	m = find(t, nui.SeatModels(w, held), "claude/claude-opus-5-5")
	if ch := nui.SeatPickModel(held, m); ch.Action != nui.SeatHandoff || ch.Program != "codex" || ch.How != "full" {
		t.Errorf("held codex to opus: %+v (row %+v)", ch, m)
	}

	// Program only: Codex runs Claude Code's opus by the pool's name.
	if ch := nui.SeatPickProgram(w, claude, "codex"); ch.Action != nui.SeatHandoff || ch.Program != "codex" ||
		ch.Model != "claude/claude-opus-5-5" || ch.How != "history" || ch.Note != "" {
		t.Errorf("claude to codex: %+v", ch)
	}

	// Both: Kimi runs only its own model; the pool's GPT needs Codex,
	// listed after its own.
	kimi := nui.Seat{Agent: client.Agent{ID: "s3", Program: "kimi", Icon: "kimi", Model: "kimi-k3", Status: client.StatusIdle},
		Own: []client.ModelOption{{Value: "kimi-k3"}}}
	ms := nui.SeatModels(w, kimi)
	gpt := find(t, ms, "codex/gpt-6-luna")
	if !gpt.Other || gpt.Program != "codex" || !gpt.Fresh {
		t.Errorf("gpt for kimi: %+v", gpt)
	}
	seenOther := false
	for _, x := range ms {
		if x.Other {
			seenOther = true
		} else if seenOther {
			t.Errorf("%s of its own listed after another program's", x.ID)
		}
	}
	if ch := nui.SeatPickModel(kimi, gpt); ch.Action != nui.SeatHandoff || ch.Program != "codex" || ch.Model != "codex/gpt-6-luna" || ch.How != "history" {
		t.Errorf("both: %+v", ch)
	}

	// A direct Claude Code session offers the pool's models of other
	// vendors as its own, taken on the same conversation through the
	// gateway (0.0.22: the model decides the way); another program offers
	// what its own sign-in runs.
	direct := claude
	direct.Agent.Direct = true
	for _, x := range nui.SeatModels(w, direct) {
		if strings.Contains(x.ID, "/") && (x.Other || x.Fresh) {
			t.Errorf("a direct session's pool model %s is a hand-off: %+v", x.ID, x)
		}
	}
	if x := find(t, nui.SeatModels(w, direct), "gpt-6.2-sol"); !x.Other || x.Program != "codex" {
		t.Errorf("codex's own model for a direct claude: %+v", x)
	}

	// A program that cannot run the model: its default, said in a line.
	ch := nui.SeatPickProgram(w, claude, "kimi")
	if ch.Action != nui.SeatHandoff || ch.Program != "kimi" || ch.Model != "kimi-k3" || !strings.Contains(ch.Note, "cannot run") {
		t.Errorf("claude to kimi: %+v", ch)
	}
	// The programs offered: the installed ones, its own first.
	var ids []string
	for _, p := range nui.SeatPrograms(w, claude) {
		ids = append(ids, p.ID)
	}
	if strings.Join(ids, ",") != "claude,codex,kimi" {
		t.Errorf("programs %v", ids)
	}
	// A stopped session switches nothing in place: a new one takes over.
	stopped := claude
	stopped.Agent.Status = client.StatusStopped
	if ch := nui.SeatPickModel(stopped, find(t, nui.SeatModels(w, stopped), "sonnet")); ch.Action != nui.SeatHandoff || ch.How != "full" {
		t.Errorf("stopped: %+v", ch)
	}
}

// A workflow step's choices are written, never run: another program's
// model changes its program too, and a program it cannot keep the model
// on falls to its default.
func TestSeatStep(t *testing.T) {
	w := seatWS()
	step := nui.Seat{Step: true, Agent: client.Agent{Program: "kimi", Model: "kimi-k3"}}
	m := find(t, nui.SeatModels(w, step), "codex/gpt-6-luna")
	if !m.Other || m.Fresh {
		t.Errorf("step row %+v", m)
	}
	if ch := nui.SeatPickModel(step, m); ch.Action != nui.SeatWrite || ch.Program != "codex" || ch.Model != "codex/gpt-6-luna" {
		t.Errorf("step model: %+v", ch)
	}
	step = nui.Seat{Step: true, Agent: client.Agent{Program: "codex", Model: "codex/gpt-6-luna"}}
	if ch := nui.SeatPickProgram(w, step, "claude"); ch.Action != nui.SeatWrite || ch.Model != "codex/gpt-6-luna" || ch.Note != "" {
		t.Errorf("step program: %+v", ch)
	}
	if ch := nui.SeatPickProgram(w, step, "kimi"); ch.Action != nui.SeatWrite || ch.Model != "kimi-k3" || ch.Note == "" {
		t.Errorf("step to kimi: %+v", ch)
	}
}

// While the agent works a change waits for its turn to end, then the new
// session takes the place.
func TestSeatWaitsForTheTurn(t *testing.T) {
	client.SetLanguage("en", true)
	nui.SetLang("en")
	src := sample.New(false)
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/board", Sync: true})
	t.Cleanup(a.Close)
	var id string
	for _, ag := range a.Workspace().Agents {
		if ag.Status == client.StatusRunning && ag.Role != client.RoleSubagent {
			id = ag.ID
			break
		}
	}
	if id == "" {
		t.Skip("no running agent in the sample")
	}
	ch := nui.SeatChange{Action: nui.SeatHandoff, Program: "codex", Model: "gpt-6.2-sol", How: "history"}
	nui.ApplySeat(a, id, ch)
	if _, ok := nui.SeatWaiting(id); !ok {
		t.Fatal("a change made during a turn did not wait")
	}
	a.Do(func(ctx context.Context, s client.Source) error { return s.Control(ctx, id, "stop") }, nil)
	if _, ok := nui.SeatWaiting(id); ok {
		t.Fatal("still waiting after the turn ended")
	}
	for _, ag := range a.Workspace().Agents {
		if ag.ID == id && ag.HandedTo == "" {
			t.Fatalf("not handed off after the turn: %+v", ag.Status)
		}
	}
}
