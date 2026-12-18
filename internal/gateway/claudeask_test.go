package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"paddock/internal/claudetui"
)

func postAs(t *testing.T, url, session, body string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest("POST", url, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if session != "" {
		req.Header.Set("X-Paddock-Session", session)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return resp, string(b)
}

// An image in a conversation's first message goes through the pool route
// to the bridge's interactive mode, pasted into its prompt.
func TestClaudeImageFirstMessageThroughPool(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake interactive claude needs a Unix terminal")
	}
	gw, _ := claudeGW(t, claudeHome(t, "a@example.com"))
	resp, body := postAs(t, gw.URL+"/v1/messages", "s1", `{"model":"claude-haiku-5-5","max_tokens":5,"stream":true,"messages":[{"role":"user","content":[
		{"type":"text","text":"what is this"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"iVBORw0KGgo="}}]}]}`)
	msg := collectAnthropic(t, body)
	if resp.StatusCode != 200 || len(msg.Content) == 0 || !strings.Contains(msg.Content[0].Text, "mode=tui") || !strings.Contains(msg.Content[0].Text, "images=1") {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
}

// A question the account's Claude Code asks ends the turn with the
// bridge's answer, not retried, no account resting; it is listed for the
// session, and answered by its number through the API, after which the
// account serves again.
func TestClaudeQuestionThroughGateway(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake interactive claude needs a Unix terminal")
	}
	old := claudetui.QuestionSettle
	claudetui.QuestionSettle = 300 * time.Millisecond
	t.Cleanup(func() { claudetui.QuestionSettle = old })
	t.Setenv("FAKE_ASK", "before")
	home := claudeHome(t, "a@example.com")
	gw, g := claudeGW(t, home, claudeHome(t, "b@example.com"))
	turn := `{"model":"claude-haiku-5-5","max_tokens":5,"messages":[{"role":"user","content":"hi"}]}`
	resp, body := postAs(t, gw.URL+"/v1/messages", "s1", turn)
	if resp.StatusCode != 400 || !strings.Contains(body, claudetui.AskedMark) || resp.Header.Get("X-Should-Retry") != "false" {
		t.Fatalf("%d %v %s", resp.StatusCode, resp.Header, body)
	}
	for _, a := range g.Snapshot().Providers[0].Accounts {
		if !a.RestUntil.IsZero() {
			t.Fatalf("%s rests", a.Label)
		}
	}
	var list struct {
		Questions []ClaudeQuestion `json:"questions"`
	}
	get := func(session string) {
		t.Helper()
		r, err := http.Get(gw.URL + "/paddock/claude/questions?session=" + session)
		if err != nil {
			t.Fatal(err)
		}
		list.Questions = nil
		_ = json.NewDecoder(r.Body).Decode(&list)
		r.Body.Close()
	}
	get("s1")
	if len(list.Questions) != 1 || len(list.Questions[0].Options) != 2 || list.Questions[0].AccountLabel == "" || list.Questions[0].ToldAt.IsZero() {
		t.Fatalf("%+v", list)
	}
	q := list.Questions[0]
	if get("s9"); len(list.Questions) != 0 {
		t.Fatalf("another session's: %+v", list)
	}
	if r, b := postAs(t, gw.URL+"/paddock/claude/questions/nope", "", `{"option":1}`); r.StatusCode != 404 {
		t.Fatalf("%d %s", r.StatusCode, b)
	}
	if r, b := postAs(t, gw.URL+"/paddock/claude/questions/"+q.ID, "", `{"option":1}`); r.StatusCode != 200 {
		t.Fatalf("%d %s", r.StatusCode, b)
	}
	dir := q.Account
	if dir == "" {
		dir = filepath.Join(os.Getenv("HOME"), ".claude")
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "asked")); string(got) != "1" {
		t.Fatalf("pressed %q in %s", got, dir)
	}
	if get("s1"); len(list.Questions) != 0 {
		t.Fatalf("still listed: %+v", list)
	}
	resp, body = postAs(t, gw.URL+"/v1/messages", "s1", strings.Replace(turn, `"hi"`, `"hi again"`, 1))
	if resp.StatusCode != 200 {
		t.Fatalf("after the answer: %d %s", resp.StatusCode, body)
	}
	// no turn of it ran -p
	if r, _ := http.Get(gw.URL + "/paddock/claude/sessions/s1/printed"); r.StatusCode != 404 {
		t.Fatalf("printed: %d", r.StatusCode)
	}
}
