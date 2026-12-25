package session

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// longCmd is a shell command as agents write them: many lines.
const longCmd = "T=/private/var/folders/xy/T/paddock-test; lsof -nP -iTCP -sTCP:LISTEN \\\n  | grep -E '4535|4536|4537' \\\n  | awk '{print $2}' \\\n  | sort -u\nls -la $T\ncat $T/log | tail -40"

// approvalSample is a-backend in a long, approval-heavy turn that runs:
// small calls each answered by a rule, a command the person allowed, one
// denied, one still running.
type approvalSample struct {
	*sample.Mock
	queue bool // three messages wait for the next turn
}

func (s approvalSample) Session(ctx context.Context, id string) (*client.SessionDetail, error) {
	d, err := s.Mock.Session(ctx, id)
	if err != nil || id != "a-backend" {
		return d, err
	}
	d.Items = approvalItems(time.Now())
	d.Busy, d.Queue, d.Goal, d.Plan = true, nil, nil, nil
	if s.queue {
		d.Queue = []client.QueuedPrompt{{ID: "q1", Text: "测试过了以后，把改动总结成一条提交信息。"}, {ID: "q2", Text: "再检查一下 docs/auth.md 是否需要更新。"}, {ID: "q3", Text: "最后把分支推上去，开一个 PR。"}}
	}
	return d, nil
}

func approvalItems(now time.Time) []client.Item {
	at := func(sec float64) time.Time { return now.Add(-time.Duration(sec * float64(time.Second))) }
	var items []client.Item
	n := 0
	call := func(t float64, kind, title, status, answer string, quiet bool) {
		n++
		id := "c" + string(rune('a'+n))
		tc := &client.ToolCall{ID: id, Title: title, Kind: kind, Status: status, Input: title}
		items = append(items, client.Item{ID: "t-" + id, Kind: "tool", Time: at(t), Tool: tc})
		if answer != "" {
			verdict := strings.ReplaceAll(answer, "_", " ")
			if quiet {
				verdict += " (auto)"
			}
			items = append(items, client.Item{ID: "p-" + id, Kind: "permission", Time: at(t), Text: title + " · " + verdict,
				Answer: answer, Quiet: quiet, Tool: &client.ToolCall{ID: id, Title: title, Kind: kind, Status: "pending"}})
		}
	}
	items = append(items, client.Item{ID: "u1", Kind: "user", Time: at(282), Text: "把三个子任务分给队友，然后看看开发端口有没有被占用。"})
	call(280, "other", "ToolSearch", "completed", "", false)
	call(278, "other", "paddock: list_teammates", "completed", "allow_once", true)
	call(276, "other", "paddock: delegate", "completed", "allow_once", true)
	call(274, "other", "paddock: delegate", "completed", "allow_once", true)
	call(272, "other", "paddock: delegate", "completed", "allow_once", true)
	items = append(items, client.Item{ID: "a1", Kind: "agent", Time: at(270), Text: "三个子任务都分出去了。现在检查端口。"})
	call(260, "execute", longCmd, "completed", "allow_once", false)
	call(250, "execute", "rm -rf ~/.paddock/cache", "failed", "reject_once", false)
	call(240, "execute", "go test ./...", "in_progress", "", false)
	return items
}

// Answered approvals leave the items and mark their calls; one with no
// call is kept, unless a rule allowed it.
func TestApprovalMarks(t *testing.T) {
	items := approvalItems(time.Now())
	items = append(items,
		client.Item{ID: "p-x", Kind: "permission", Text: "paddock: delegate · allow once (auto)", Answer: "allow_once", Quiet: true},
		client.Item{ID: "p-y", Kind: "permission", Text: "Run make · reject once", Answer: "reject_once"},
		client.Item{ID: "p-w", Kind: "permission", Text: "Edit a.go", Approval: "ap-9", Tool: &client.ToolCall{ID: "cb"}})
	got, marks := approvalMarks(items, nil)
	var ids []string
	for _, it := range got {
		if it.Kind == "permission" {
			ids = append(ids, it.ID)
		}
	}
	if strings.Join(ids, ",") != "p-y,p-w" {
		t.Errorf("permissions kept %q, want the denied one with no call and the one waiting", ids)
	}
	if m := marks["t-cc"]; m.verdict != "allow once (auto)" || m.denied {
		t.Errorf("auto mark %+v", m)
	}
	if m := marks["t-ch"]; !m.denied {
		t.Errorf("denied mark %+v", m)
	}
	if _, ok := marks["t-cb"]; ok {
		t.Error("a call with no approval got a mark")
	}
	plain := []client.Item{{ID: "x", Kind: "user"}}
	if out, m := approvalMarks(plain, nil); &out[0] != &plain[0] || m != nil {
		t.Error("items copied with nothing to take out")
	}
}

// While the turn runs, the finished calls the answered approvals stood
// between fold into one quiet line; the command allowed is a card with
// its mark, not repeated; a denial says so; the running call stays.
func TestApprovalHeavyTurnFolds(t *testing.T) {
	a := convApp(t, approvalSample{Mock: sample.New(false)}, "en")
	tt := window(t, a.View, 1440, 1000)
	frames(tt, 3)
	if !tt.HasText("Started 3 teammates · 2 more steps") {
		t.Errorf("the small calls did not fold: %q", tt.Texts())
	}
	for _, s := range []string{"paddock: delegate", "ToolSearch", "Answered", "allow once (auto)"} {
		if tt.HasText(s) {
			t.Errorf("%q shows: %q", s, tt.Texts())
		}
	}
	if !tt.HasText("Denied") || !tt.HasText("go test ./...") {
		t.Errorf("the denial or the running call went: %q", tt.Texts())
	}
	n := 0
	for _, x := range tt.Texts() {
		if strings.Contains(x, "lsof") && x != longCmd { // the card's label keeps the whole command
			n++
		}
	}
	if n != 1 {
		t.Errorf("the command shows %d times: %q", n, tt.Texts())
	}
	// The working line is in the composer, the round button Stop.
	if !tt.HasText(nui.T("Working for {0}", spanText(282*time.Second))) && !strings.Contains(strings.Join(tt.Texts(), "|"), "Working for 4 min") {
		t.Errorf("no working line: %q", tt.Texts())
	}
	if err := tt.Click("Stop"); err != nil {
		t.Errorf("no Stop: %v", err)
	}
}

// TestApprovalShots renders the approval-heavy turn, desktop and phone,
// in Chinese: CONV_SHOTS=<dir> go test ./nui/pages/session -run TestApprovalShots.
func TestApprovalShots(t *testing.T) {
	dir := os.Getenv("CONV_SHOTS")
	if dir == "" {
		t.Skip("CONV_SHOTS not set")
	}
	for _, tc := range []struct {
		name  string
		w, h  int
		phone bool
		open  bool
	}{
		{"wide", 1440, 900, false, false},
		{"wide-open", 1440, 900, false, true},
		{"phone", 360, 780, true, false},
		{"wide-queue", 1440, 900, false, false},
		{"phone-queue", 360, 780, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client.SetLanguage("zh", false)
			src := approvalSample{Mock: sample.New(false), queue: strings.HasSuffix(tc.name, "queue")}
			var a *nui.App
			if tc.phone {
				a, _ = newAppOn(t, func(*sample.Mock) client.Source { return src }, "/session/a-backend", true)
				nui.SetLang("zh")
				t.Cleanup(func() { nui.SetLang("en") })
			} else {
				a = convApp(t, src, "zh")
			}
			view := a.View
			if tc.phone {
				view = a.PhoneView("/session/a-backend")
			}
			tt := window(t, view, float32(tc.w), float32(tc.h), ui.TesterOptions{})
			if tc.phone {
				tt.SetInsets(47, 0, 34, 0)
			}
			tt.SetScale(2)
			frames(tt, 3)
			if tc.open {
				st := pageStateOf(a).states["a-backend"]
				st.open.Add("t-cb\x00steps")
				st.open.Add("t-cg")
				frames(tt, 2)
			}
			toEnd(t, a, tt)
			nuitest.SavePNG(t, filepath.Join(dir, "approvals-"+tc.name+".png"), tt.Image())
		})
	}
}

// A search finds no answered approval (it is no row); an approval
// something is anchored to stays an item.
func TestApprovalMarksAnchoredAndFind(t *testing.T) {
	items := approvalItems(time.Now())
	got, _ := approvalMarks(items, map[string]bool{"p-cg": true})
	kept := false
	for _, it := range got {
		kept = kept || it.ID == "p-cg"
		if it.ID == "p-cc" {
			t.Error("an answered approval stayed")
		}
	}
	if !kept {
		t.Error("the anchored approval went")
	}
}

// The queue sits on the composer; a phone with a draft while the agent
// works still has a Stop.
func TestQueueOnComposerAndPhoneStop(t *testing.T) {
	src := approvalSample{Mock: sample.New(false), queue: true}
	a, m := newAppOn(t, func(*sample.Mock) client.Source { return src }, "/session/a-backend", true)
	tt := window(t, a.PhoneView("/session/a-backend"), 360, 780)
	frames(tt, 3)
	if !tt.HasText("Queued") {
		t.Fatalf("no queue: %q", tt.Texts())
	}
	pageStateOf(a).states["a-backend"].comp.text.Set("one more")
	frames(tt, 2)
	if err := tt.Click("Stop"); err != nil {
		t.Fatalf("no Stop with a draft on a phone: %v", err)
	}
	_ = m
}
