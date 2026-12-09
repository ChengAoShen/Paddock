package agentd

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/applog"
)

// A turn goes through with the log verbose: the log has the agent
// process, the ACP methods and their timings, and none of what the person
// wrote or the agent answered; the diagnostics of the conversation have
// its events by kind, and none of it either.
func TestDiagnoseKeepsNoContent(t *testing.T) {
	logHome := t.TempDir()
	applog.Start(logHome)
	t.Cleanup(applog.Stop)
	if err := applog.SaveSetting(logHome, applog.Setting{Level: applog.LevelVerbose}); err != nil {
		t.Fatal(err)
	}
	m := newManager(t)
	m.log = slog.New(applog.Handler())
	m.opts.Log = m.log
	const marker = "MARKER-only-the-person-knows"
	ctx := context.Background()
	meta, err := m.Create(ctx, CreateRequest{Agent: "fake", Dir: t.TempDir(), Prompt: &PromptRequest{Text: "hello " + marker}})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := m.Events(ctx, meta.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if text := until(t, m, ch, "", isKind(EventTurnEnd)); !strings.Contains(text, marker) {
		t.Fatalf("the fake agent did not echo: %q", text)
	}
	var log strings.Builder
	applog.Flush() // records wait in memory a few seconds
	ents, _ := os.ReadDir(applog.Dir(logHome))
	for _, e := range ents {
		b, _ := os.ReadFile(filepath.Join(applog.Dir(logHome), e.Name()))
		log.Write(b)
	}
	for _, want := range []string{"agent process started", "method=session/prompt", "method=initialize", "took="} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("the log has no %q:\n%s", want, log.String())
		}
	}
	if strings.Contains(log.String(), marker) {
		t.Fatalf("the log has the conversation:\n%s", log.String())
	}

	srv := httptest.NewServer(m.Handler())
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/v1/diagnose?session=" + meta.ID)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	d := string(b)
	for _, want := range []string{"Paddock diagnostics", "== Conversation " + meta.ID + " ==", "agent=fake", "prompt", "update:agent_message_chunk", "turn_end:end_turn", "== Run defaults =="} {
		if !strings.Contains(d, want) {
			t.Errorf("the diagnostics have no %q:\n%s", want, d)
		}
	}
	if strings.Contains(d, marker) {
		t.Fatalf("the diagnostics have the conversation:\n%s", d)
	}
}
