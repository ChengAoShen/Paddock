package session

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// convSample is the sample whose Backend conversation has two finished
// turns and one running: what the conversation looks like while an agent
// works (a running step, an approval waiting, messages queued, a goal).
type convSample struct {
	*sample.Mock
	retry bool // the running turn waits to retry after a rate limit
	idle  bool // no turn running: the conversation ends at turn 2
}

// Workspace has the conversation Backend took over (a hand-off): its
// history, in the line at the top, not in the tree.
func (s convSample) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if err != nil {
		return w, err
	}
	for _, a := range w.Agents {
		if a.ID == "a-backend" {
			old := a
			old.ID, old.Role, old.ParentID, old.HandedTo, old.ProgramName, old.Icon = "a-backend-0", client.RoleHistory, a.ID, a.ID, "Claude Code", "claude"
			w.Agents = append(w.Agents, old)
			break
		}
	}
	return w, nil
}

func (s convSample) Session(ctx context.Context, id string) (*client.SessionDetail, error) {
	d, err := s.Mock.Session(ctx, id)
	if err != nil || id != "a-backend" {
		return d, err
	}
	now := time.Now()
	at := func(sec float64) time.Time { return now.Add(-time.Duration(sec * float64(time.Second))) }
	n := 0
	var items []client.Item
	add := func(it client.Item) {
		n++
		if it.ID == "" {
			it.ID = "cv-" + string(rune('a'+n/26)) + string(rune('a'+n%26))
		}
		items = append(items, it)
	}
	tool := func(t float64, kind, title, status string, dur float64) {
		add(client.Item{Kind: "tool", Time: at(t), Duration: dur, Tool: &client.ToolCall{Title: title, Kind: kind, Status: status}})
	}
	// A greeting: one word, and a long reply right under it.
	add(client.Item{ID: "u0", Kind: "user", Time: at(3600), Text: "你好"})
	add(client.Item{ID: "a0", Kind: "agent", Time: at(3590), Text: "你好！模型 `group/auto` 的元数据没有找到，先用备用元数据；这可能会降低性能，也可能让上下文窗口的估计不准。需要的话可以在设置里换一个模型。"})
	// Turn 1, finished: four minutes of work, two files changed.
	add(client.Item{ID: "u1", Kind: "user", Time: at(3000), Text: "给 FinishLogin 加上挑战过期检查，然后跑一遍 internal/auth 的测试。"})
	add(client.Item{Kind: "thought", Time: at(2995), Duration: 6, Text: "先看 passkey.go 里挑战是怎么存的。"})
	tool(2990, "read", "Read internal/auth/passkey.go", "completed", 1)
	tool(2985, "search", "Search \"expires\" in internal/auth", "completed", 1)
	add(client.Item{Kind: "thought", Time: at(2980), Duration: 4, Text: "挑战没有过期时间，需要在存储时记下。"})
	tool(2975, "execute", "go build ./...", "completed", 3)
	add(client.Item{Kind: "tool", Time: at(2950), Duration: 2, Tool: &client.ToolCall{Title: "Edit internal/auth/passkey.go", Kind: "edit", Status: "completed",
		Locations: []string{"internal/auth/passkey.go"}, Diff: "--- a/internal/auth/passkey.go\n+++ b/internal/auth/passkey.go\n@@ -20,6 +20,11 @@\n type challenge struct {\n \tvalue []byte\n+\texpires time.Time\n }\n+\n+func (c challenge) expired(now time.Time) bool {\n+\treturn now.After(c.expires)\n+}\n-\t// TODO: expiry\n"}})
	add(client.Item{Kind: "tool", Time: at(2900), Duration: 2, Tool: &client.ToolCall{Title: "Edit internal/auth/passkey_test.go", Kind: "edit", Status: "completed",
		Locations: []string{"internal/auth/passkey_test.go"}, Diff: "--- a/internal/auth/passkey_test.go\n+++ b/internal/auth/passkey_test.go\n@@ -10,3 +10,6 @@\n+func TestExpired(t *testing.T) {\n+\t// a challenge past its time is refused\n+}\n"}})
	tool(2850, "execute", "go test ./internal/auth/...", "completed", 9)
	add(client.Item{ID: "a1", Kind: "agent", Time: at(2760), Text: "已经加上了挑战过期检查：\n\n" +
		"1. `challenge` 结构里新增 `expires` 字段，`BeginLogin` 存挑战时写入五分钟后的时间。\n" +
		"2. `FinishLogin` 在验证签名之前先调用 `expired(now)`，过期就返回 `ErrChallengeExpired`，前端会提示重新发起登录。\n" +
		"3. 新增 `TestExpired`，用一个假时钟覆盖了刚好过期和未过期两种情况。\n\n" +
		"`go test ./internal/auth/...` 全部通过（0.41 秒）。这段说明故意写得长一些，好让鼠标停在上面时能看出操作按钮是否压在文字上：按钮应该在文字上方单独占一行，而不是盖住第一行字。"})
	// Turn 2, finished.
	add(client.Item{ID: "u2", Kind: "user", Time: at(1200), Text: "顺便把 handlers.go 里的错误信息改清楚一点。"})
	tool(1190, "read", "Read internal/auth/handlers.go", "completed", 1)
	add(client.Item{Kind: "tool", Time: at(1150), Duration: 2, Tool: &client.ToolCall{Title: "Edit internal/auth/handlers.go", Kind: "edit", Status: "completed",
		Locations: []string{"internal/auth/handlers.go"}, Diff: "--- a/internal/auth/handlers.go\n+++ b/internal/auth/handlers.go\n@@ -88,2 +88,2 @@\n-\thttp.Error(w, \"bad\", 400)\n+\thttp.Error(w, \"passkey challenge expired, start again\", 400)\n"}})
	add(client.Item{ID: "a2", Kind: "agent", Time: at(1080), Text: "改好了：过期时返回“passkey challenge expired, start again”。"})
	if s.idle {
		d.Items, d.Busy, d.Goal, d.Queue = items, false, nil, nil
		return d, nil
	}
	// Turn 3, running for 72 seconds.
	add(client.Item{ID: "u3", Kind: "user", Time: at(72), Text: "现在跑一遍完整的测试套件，看看有没有回归。"})
	add(client.Item{Kind: "thought", Time: at(70), Duration: 3, Text: "先 vet 再 test。"})
	tool(66, "read", "Read go.mod", "completed", 1)
	tool(60, "execute", "go vet ./...", "completed", 5)
	if s.retry {
		add(client.Item{Kind: "notice", Time: at(3), Text: "Retrying the request · attempt 2 of 10 · in 15s · rate limited",
			Note: &client.Note{Kind: "notice", Severity: "warning", Title: "Retrying the request", Detail: "attempt 2 of 10 · in 15s · rate limited"}})
	} else {
		add(client.Item{Kind: "tool", Time: at(40), Tool: &client.ToolCall{Title: "go test ./...", Kind: "execute", Status: "in_progress", Input: "go test ./...",
			Output: "ok  \tpaddock/web/internal/auth\t0.412s\nok  \tpaddock/web/internal/store\t1.020s"}})
	}
	add(client.Item{Kind: "permission", Time: at(10), Text: "Edit internal/auth/passkey.go", Approval: "ap-2",
		Tool: &client.ToolCall{Title: "Edit internal/auth/passkey.go", Kind: "edit", Status: "pending"}})
	d.Items = items
	d.Queue = []client.QueuedPrompt{{ID: "q1", Text: "测试过了以后，把改动总结成一条提交信息。", Time: at(20)},
		{ID: "q2", Text: "再检查一下 docs/auth.md 是否需要更新。", Time: at(15)}}
	d.Goal = &client.Goal{Objective: "认证相关测试连续 50 次全部通过", By: client.GoalByPaddock, Status: client.GoalRunning, Round: 3, MaxRounds: 10, Seconds: 1460}
	d.Busy = true
	return d, nil
}

// convApp is the App over convSample, in Chinese.
func convApp(t *testing.T, src client.Source, lang string) *nui.App {
	t.Helper()
	nui.SetLang(lang)
	client.SetLanguage(lang, lang == "en")
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false; nui.SetLang("en") })

	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/session/a-backend", Sync: true})
	t.Cleanup(a.Close)
	a.SaveSettings(func(s *nui.Settings) { s.Language = lang; s.TurnsOpen = true })
	return a
}

// TestConvShots renders the conversation while an agent works, wide and
// as a narrow column, in Chinese:
// CONV_SHOTS=<dir> go test ./nui/pages/session -run TestConvShots.
func TestConvShots(t *testing.T) {
	dir := os.Getenv("CONV_SHOTS")
	if dir == "" {
		t.Skip("CONV_SHOTS not set")
	}
	for _, tc := range []struct {
		name  string
		retry bool
		w, h  int
		do    func(t testing.TB, a *nui.App, tt *ui.Tester)
	}{
		{"wide", false, 1440, 1000, notSent},
		{"narrow", false, 540, 1000, notSent},
		{"wide-retry", true, 1440, 1000, nil},
		{"wide-top", false, 1440, 1000, func(t testing.TB, a *nui.App, tt *ui.Tester) { scrollUp(t, a, tt, 1100) }},
		{"wide-hover", false, 1440, 1000, func(t testing.TB, a *nui.App, tt *ui.Tester) {
			scrollUp(t, a, tt, 1100)
			hoverText(tt, "按钮应该在文字上方")
		}},
		{"narrow-hover", false, 540, 1000, func(t testing.TB, a *nui.App, tt *ui.Tester) {
			scrollUp(t, a, tt, 270)
			hoverText(tt, "按钮应该在文字上方")
		}},
		// The owner's case: a one-word message right over a long reply.
		{"wide-hover-short", false, 1440, 1000, func(t testing.TB, a *nui.App, tt *ui.Tester) { scrollUp(t, a, tt, 1100); hoverText(tt, "你好") }},
		{"narrow-hover-short", false, 540, 1000, func(t testing.TB, a *nui.App, tt *ui.Tester) { scrollUp(t, a, tt, 270); hoverText(tt, "你好") }},
		// The latest finished reply shows its row; an earlier one on hover.
		// A narrow column's header: the name, its state and one ⋯ with the rest.
		{"narrow-menu", false, 540, 1000, func(_ testing.TB, _ *nui.App, tt *ui.Tester) { headMenu(tt) }},
		{"wide-idle", false, 1440, 1000, toEnd},
		{"narrow-idle", false, 540, 1000, toEnd},
		{"wide-hover-reply", false, 1440, 1000, func(t testing.TB, a *nui.App, tt *ui.Tester) {
			scrollUp(t, a, tt, 1100)
			hoverText(tt, "需要的话可以")
		}},
		{"narrow-hover-reply", false, 540, 1000, func(t testing.TB, a *nui.App, tt *ui.Tester) {
			scrollUp(t, a, tt, 270)
			hoverText(tt, "需要的话可以")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client.SetLanguage("zh", false) // the sample's own words in Chinese too
			a := convApp(t, convSample{Mock: sample.New(false), retry: tc.retry, idle: tc.name == "wide-idle" || tc.name == "narrow-idle"}, "zh")
			tt := window(t, a.View, float32(tc.w), float32(tc.h), ui.TesterOptions{})
			tt.SetScale(2)
			tt.Frame()
			tt.Frame()
			if tc.do != nil {
				tc.do(t, a, tt)
			}
			tt.Frame()
			tt.Frame()
			nuitest.SavePNG(t, filepath.Join(dir, "conv-"+tc.name+".png"), tt.Image())
		})
	}
}

// notSent puts a message that did not go at the end.
func notSent(t testing.TB, a *nui.App, tt *ui.Tester) {
	stateOf(a, "a-backend").comp.sent.Set(&sentMsg{text: "顺便看看 store 包。", err: "无法连接 Hub"})
	for i := 0; i < 3; i++ {
		tt.Frame()
		showing(t, a, "a-backend").list.ScrollToEnd()
		tt.Advance(time.Second)
	}
}

// headMenu opens the header's ⋯ (the topmost More).
func headMenu(tt *ui.Tester) {
	var at *ui.AccessInfo
	for _, x := range tt.AccessAll() {
		if x.Name == nui.T("More") && x.Bounds.Y > 60 && (at == nil || x.Bounds.Y < at.Bounds.Y) {
			x := x
			at = &x
		}
	}
	if at != nil {
		tt.ClickAt(ui.Point{X: at.Bounds.X + at.Bounds.W/2, Y: at.Bounds.Y + at.Bounds.H/2})
		tt.Frame()
	}
}

// toEnd goes to the end, the pointer off the conversation.
func toEnd(t testing.TB, a *nui.App, tt *ui.Tester) {
	for i := 0; i < 3; i++ {
		showing(t, a, "a-backend").list.ScrollToEnd()
		tt.Advance(time.Second)
		tt.Frame()
	}
}

// scrollUp scrolls the conversation (at x) to its start.
func scrollUp(t testing.TB, a *nui.App, tt *ui.Tester, x float32) {
	for i := 0; i < 4; i++ {
		showing(t, a, "a-backend").list.ScrollTo(0, style.Start)
		tt.Advance(time.Second)
		tt.Frame()
	}
}

// hoverText puts the pointer on the text that contains s.
func hoverText(tt *ui.Tester, s string) {
	texts := tt.Texts()
	if slices.Contains(texts, s) {
		texts = []string{s}
	}
	for _, x := range texts {
		if strings.Contains(x, s) {
			if r, ok := tt.Find(x); ok {
				tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
				tt.Frame()
				tt.Advance(300 * time.Millisecond) // the row fades in
				tt.Frame()
			}
			return
		}
	}
}
