package agentd

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"
)

// A goal set with pictures sends them with the prompt that starts it, and
// only with that one (the next round goes without).
func TestGoalImages(t *testing.T) {
	goalTimes(t)
	m := newManager(t)
	srv := httptest.NewServer(m.Handler())
	defer srv.Close()
	r := &Remote{Base: srv.URL, HTTP: srv.Client()}
	ctx := context.Background()
	meta, err := m.Create(ctx, CreateRequest{Agent: "fake", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := m.Events(ctx, meta.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	png := base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\nnot really"))
	req := GoalRequest{Action: "set", Objective: "match the picture", MaxRounds: 2,
		Images: []ImageInput{{Data: png, MimeType: "image/png"}}}
	if err := r.do(ctx, "POST", "/v1/sessions/"+meta.ID+"/goal", req, nil); err != nil {
		t.Fatal(err)
	}
	var got []int
	timeout := time.After(15 * time.Second)
	for len(got) < 2 {
		select {
		case e := <-ch:
			if e.Kind != EventPrompt {
				continue
			}
			var p PromptRecord
			_ = json.Unmarshal(e.Data, &p)
			if p.Origin == OriginGoal {
				got = append(got, len(p.Images))
			}
		case <-timeout:
			t.Fatalf("goal prompts' pictures so far %v", got)
		}
	}
	if got[0] != 1 || got[1] != 0 {
		t.Errorf("pictures with the goal's prompts = %v, want [1 0]", got)
	}
}
