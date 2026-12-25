package session

import (
	"context"
	"fmt"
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

// longTurn is a-backend after one long turn: 100 calls (commands, reads,
// searches, three delegates that started teammates), about 20 of them
// answered approvals, one failed; busy, the last call still runs.
type longTurn struct {
	*sample.Mock
	busy bool
}

func (s longTurn) Session(ctx context.Context, id string) (*client.SessionDetail, error) {
	d, err := s.Mock.Session(ctx, id)
	if err != nil || id != "a-backend" {
		return d, err
	}
	d.Items = longTurnItems(time.Now(), s.busy)
	d.Busy, d.Queue, d.Goal, d.Plan = s.busy, nil, nil, nil
	return d, nil
}

func longTurnItems(now time.Time, busy bool) []client.Item {
	at := func(sec int) time.Time { return now.Add(-time.Duration(sec) * time.Second) }
	items := []client.Item{{ID: "u1", Kind: "user", Time: at(2000), Text: "把登录模块整理一遍，跑完所有测试。"}}
	for n := 0; n < 100; n++ {
		id := fmt.Sprintf("c%03d", n)
		kind, title := "execute", fmt.Sprintf("T=/private/var/folders/xy/T/run-%d; lsof -nP -iTCP | grep 453%d\nls $T", n, n%10)
		switch n % 4 {
		case 1:
			kind, title = "read", fmt.Sprintf("Read internal/auth/file%d.go", n)
		case 2:
			kind, title = "search", fmt.Sprintf("Search \"token\" in pkg%d", n)
		}
		status := "completed"
		if n == 60 {
			status = "failed"
		}
		if n == 99 && busy {
			status = "in_progress"
		}
		it := client.Item{ID: "t-" + id, Kind: "tool", Time: at(1900 - n*10), Duration: 1, Tool: &client.ToolCall{ID: id, Title: title, Kind: kind, Status: status}}
		if n >= 10 && n < 13 { // delegates that started teammates
			it = client.Item{ID: "t-" + id, Kind: "subagent", Time: it.Time, Sub: &client.SubAgentRef{SessionID: "a-sub-" + id, Name: "队友", Task: "子任务", Status: client.StatusRunning}}
		}
		items = append(items, it)
		if n%5 == 0 { // an answered approval, by a rule or the person
			quiet := n%10 == 0
			v := "allow once"
			if quiet {
				v += " (auto)"
			}
			items = append(items, client.Item{ID: "p-" + id, Kind: "permission", Time: it.Time, Text: title + " · " + v, Answer: "allow_once", Quiet: quiet,
				Tool: &client.ToolCall{ID: id, Title: title, Kind: kind, Status: "pending"}})
		}
		if n%25 == 24 {
			items = append(items, client.Item{ID: "th-" + id, Kind: "thought", Time: it.Time, Duration: 2, Text: "继续。"})
		}
	}
	if !busy {
		items = append(items, client.Item{ID: "a1", Kind: "agent", Time: at(900), Text: "整理完了，测试全部通过（有一次命令失败，已重跑）。"})
	}
	return items
}

// A turn of 100 calls and 20 answered approvals takes one screen: over,
// the message, "Worked for … · 100 steps" and the answer (and the step
// that failed); running, the calls fold into a few quiet lines around the
// failed one and the running one.
func TestLongTurnOneScreen(t *testing.T) {
	for _, busy := range []bool{false, true} {
		t.Run(fmt.Sprint("busy=", busy), func(t *testing.T) {
			a := convApp(t, longTurn{Mock: sample.New(false), busy: busy}, "en")
			a.SaveSettings(func(s *nui.Settings) { s.TurnsOpen = false }) // as by default
			tt := window(t, a.View, 1440, 900)
			frames(tt, 3)
			toEnd(t, a, tt)
			if !tt.HasText("把登录模块整理一遍，跑完所有测试。") {
				t.Errorf("the message is off the screen: %q", tt.Texts())
			}
			texts := strings.Join(tt.Texts(), "|")
			if busy {
				if !strings.Contains(texts, "Started 3 teammates") {
					t.Errorf("the teammates did not join a run: %q", texts)
				}
			} else {
				if !tt.HasText("整理完了，测试全部通过（有一次命令失败，已重跑）。") || !strings.Contains(texts, "100 steps") {
					t.Errorf("no answer or step count: %q", texts)
				}
			}
			for _, s := range []string{"Answered", "allow once", "Read internal/auth/file1.go"} {
				if strings.Contains(texts, s) {
					t.Errorf("%q shows", s)
				}
			}
			// The failed step stays, and the whole turn is above the composer.
			if r, ok := tt.Find(nui.T("Send a message")); ok {
				if m, ok := tt.Find("把登录模块整理一遍，跑完所有测试。"); !ok || m.Y < 0 || m.Y > r.Y {
					t.Errorf("the turn does not fit one screen: message at %+v, composer at %+v", m, r)
				}
			}
		})
	}
}

// TestLongTurnShots renders it, desktop zh 1440 and phone 360:
// CONV_SHOTS=<dir> go test ./nui/pages/session -run TestLongTurnShots.
func TestLongTurnShots(t *testing.T) {
	dir := os.Getenv("CONV_SHOTS")
	if dir == "" {
		t.Skip("CONV_SHOTS not set")
	}
	for _, tc := range []struct {
		name  string
		phone bool
		busy  bool
	}{{"wide-done", false, false}, {"wide-running", false, true}, {"phone-done", true, false}, {"phone-running", true, true}} {
		t.Run(tc.name, func(t *testing.T) {
			client.SetLanguage("zh", false)
			src := longTurn{Mock: sample.New(false), busy: tc.busy}
			var a *nui.App
			w, h := 1440, 900
			if tc.phone {
				a, _ = newAppOn(t, func(*sample.Mock) client.Source { return src }, "/session/a-backend", true)
				nui.SetLang("zh")
				t.Cleanup(func() { nui.SetLang("en") })
				w, h = 360, 780
			} else {
				a = convApp(t, src, "zh")
			}
			a.SaveSettings(func(s *nui.Settings) { s.TurnsOpen = false; s.Language = "zh" })
			v := a.View
			if tc.phone {
				v = a.PhoneView("/session/a-backend")
			}
			tt := window(t, v, float32(w), float32(h), ui.TesterOptions{})
			if tc.phone {
				tt.SetInsets(47, 0, 34, 0)
			}
			tt.SetScale(2)
			frames(tt, 3)
			toEnd(t, a, tt)
			nuitest.SavePNG(t, filepath.Join(dir, "longturn-"+tc.name+".png"), tt.Image())
		})
	}
}
