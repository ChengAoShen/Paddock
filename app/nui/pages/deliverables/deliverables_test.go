package deliverables

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// linkSample adds a presented link and a tool's screenshot to the sample.
type linkSample struct{ *sample.Mock }

func (s linkSample) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if w == nil {
		return w, err
	}
	cp := *w
	cp.Deliverables = append([]client.Deliverable{
		{ID: "d-link", TaskID: "t-passkey", SessionID: "a-lead", Agent: "Lead", Icon: "claudecode", Title: "Staging site", Kind: "url", Path: "https://staging.example.com", Version: 1, Created: time.Now().Add(-3 * time.Minute), Presented: true},
		{ID: "d-tool", TaskID: "t-passkey", SessionID: "a-lead", Agent: "Lead", Icon: "claudecode", Title: "Screenshot", Kind: "image", Path: "tool://a-lead/x/0", Version: 1, Created: time.Now().Add(-4 * time.Minute)},
	}, w.Deliverables...)
	return &cp, err
}

// reset puts the control row back as the app starts.

func zhApp(t *testing.T, start string, w int) (*nui.App, *ui.Tester) {
	t.Helper()

	client.SetLanguage("zh", false)
	nui.SetLang("zh")
	nui.SyncReads = true
	t.Cleanup(func() {

		nui.SyncReads = false
		nui.SetLang("en")
		client.SetLanguage("en", true)
	})
	b := nui.NewSourceBackend(linkSample{sample.New(false)}, nui.Platform{OS: "darwin", Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
	tt := ui.NewTester(a.View, w, 900)
	for range 4 {
		tt.Frame()
	}
	return a, tt
}

func frames(tt *ui.Tester) {
	for range 3 {
		tt.Frame()
	}
}

// In Chinese the cards' kinds, the Hub's own titles and the ages are
// Chinese; a presented link opens a plain line, not the Hub's 404.
func TestDeliverablesChinese(t *testing.T) {
	a, tt := zhApp(t, "/deliverables", 1440)
	pageStateOf(a).others = true
	frames(tt)
	for _, s := range []string{"图片", "文档", "网址", "截图", "3 分钟前", "3 个版本"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	// What the page is for is the title's hover tip, not a line under it
	// (SPEC §11.3).
	if tt.HasText("Agent 分享的截图、文档和页面") {
		t.Errorf("the page's explanation is still a line under its title")
	}
	for _, s := range []string{"image", "markdown", "diff", "Screenshot", "url"} {
		if tt.HasText(s) {
			t.Errorf("English %q left", s)
		}
	}
	_, tt = zhApp(t, "/deliverables/d-link", 1440)
	if !tt.HasText("这是一个网址") || !tt.HasText("在浏览器中打开") {
		t.Errorf("link: %q", tt.Texts())
	}
	for _, s := range tt.Texts() {
		if strings.Contains(s, "404") || strings.Contains(s, "无法加载") {
			t.Errorf("link shows %q", s)
		}
	}
}

// By default only what agents presented shows; "其他文件" adds what tools
// wrote; a file that is gone says so on its card.
func TestDeliverablesDefault(t *testing.T) {
	_, tt := zhApp(t, "/deliverables", 1440)
	for _, s := range []string{"设计笔记", "登录耗时", "上线检查单", "原文件已不在", "网址"} {
		if !tt.HasText(s) {
			t.Errorf("default: no %q", s)
		}
	}
	for _, s := range []string{"passkey.go 改动", "webauthn-notes.txt", "截图"} {
		if slices.Contains(tt.Texts(), s) {
			t.Errorf("default shows %q", s)
		}
	}
	if err := tt.Click("其他文件"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	for _, s := range []string{"webauthn-notes.txt", "截图", "设计笔记"} {
		if !slices.Contains(tt.Texts(), s) {
			t.Errorf("with other files: no %q", s)
		}
	}
}

// The row's filters: type, project, conversation, name; sort by name.
func TestDeliverablesFilters(t *testing.T) {
	a, tt := zhApp(t, "/deliverables", 1440)
	cards := func() []string {
		var out []string
		for _, s := range []string{"登录耗时", "设计笔记", "上线检查单", "通行密钥威胁模型", "定价方案 B", "登录原型", "poll.go（已修复）", "Staging site", "通行密钥登录（截图）"} {
			if tt.HasText(s) {
				out = append(out, s)
			}
		}
		return out
	}
	check := func(what string, want ...string) {
		t.Helper()
		frames(tt)
		got := cards()
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	pageStateOf(a).typeF = "data"
	check("data", "登录耗时")
	pageStateOf(a).typeF = "doc"
	check("doc", "设计笔记", "上线检查单", "通行密钥威胁模型")
	pageStateOf(a).typeF = "web"
	check("web", "登录原型", "Staging site")
	pageStateOf(a).typeF, pageStateOf(a).convF = "all", "a-lead"
	check("lead", "设计笔记", "上线检查单", "Staging site")
	pageStateOf(a).convF, pageStateOf(a).query = "all", "上线"
	check("search", "上线检查单")
	pageStateOf(a).query = ""
	pageStateOf(a).typeF = "code"
	check("code", "poll.go（已修复）")
	pageStateOf(a).typeF, pageStateOf(a).sortBy = "all", "name"
	frames(tt)
	poll, _ := tt.Find("poll.go（已修复）")
	b, _ := tt.Find("登录耗时")
	if poll.Y > b.Y || (poll.Y == b.Y && poll.X > b.X) {
		t.Errorf("by name: poll.go at %v after 登录耗时 at %v", poll, b)
	}
	pageStateOf(a).sortBy, pageStateOf(a).projectF = "time", "infra"
	check("project without deliverables")
}

// Opened from a conversation's menu (?session=) the page shows that
// conversation's deliverables.
func TestDeliverablesFromConversation(t *testing.T) {
	_, tt := zhApp(t, "/deliverables?session=a-backend", 1440)
	if !tt.HasText("登录耗时") || tt.HasText("设计笔记") {
		t.Errorf("from a-backend: %q", tt.Texts())
	}
}

// Right-click and "⋯" give one menu; Finder only for a file here,
// download for one on another machine.
func TestDeliverablesMenu(t *testing.T) {
	_, tt := zhApp(t, "/deliverables", 1440)
	if err := tt.RightClick("设计笔记"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	m := tt.Menu()
	for _, s := range []string{"打开", "在 Finder 中显示", "复制路径", "打开产生它的对话", "重命名…", "从列表移除"} {
		if !slices.ContainsFunc(m, func(x string) bool { return strings.HasPrefix(x, s) }) {
			t.Errorf("menu has no %q: %q", s, m)
		}
	}
	tt.CloseMenu()
	tt.Frame()
	if err := tt.RightClick("通行密钥威胁模型"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if m := tt.Menu(); slices.ContainsFunc(m, func(x string) bool { return strings.HasPrefix(x, "在 Finder 中显示") }) {
		t.Errorf("a file on build-server offers Finder: %q", m)
	}
	tt.CloseMenu()
	tt.Frame()
	if err := tt.RightClick("Staging site"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if m := tt.Menu(); !slices.ContainsFunc(m, func(x string) bool { return strings.HasPrefix(x, "复制链接") }) {
		t.Errorf("a link has no copy link: %q", m)
	}
}

// Rename changes the name shown only; remove hides the card, and Undo in
// the toast brings it back.
func TestDeliverablesRenameRemove(t *testing.T) {
	a, tt := zhApp(t, "/deliverables", 1440)
	if err := tt.RightClick("设计笔记"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("重命名…"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	if !tt.HasText("只改这里显示的名字，不改文件。") {
		t.Fatalf("rename dialog: %q", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyA) // the field is focused
	tt.Type("认证方案")
	frames(tt)
	tt.Key(0, ui.KeyEnter)
	frames(tt)
	if !tt.HasText("认证方案") || tt.HasText("设计笔记") {
		t.Errorf("after rename: %q", tt.Texts())
	}
	for _, d := range a.Workspace().Deliverables {
		if d.ID == "d-notes" && (d.Path != "docs/passkey-design.md" || d.AgentTitle == "") {
			t.Errorf("renamed record %+v", d)
		}
	}
	if err := tt.RightClick("认证方案"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("从列表移除"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	if tt.HasText("认证方案") || !tt.HasText("撤销") {
		t.Fatalf("after remove: %q", tt.Texts())
	}
	if err := tt.Click("撤销"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	if !tt.HasText("认证方案") {
		t.Errorf("after undo: %q", tt.Texts())
	}
}

// Pictures (zh, 1440 and 1000): NUI_SHOTS=dir go test ./nui/pages/deliverables -run TestDeliverablesShots.
func TestDeliverablesShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	for _, width := range []int{1440, 1000} {
		shot := func(tt *ui.Tester, name string) {
			tt.SetScale(2)
			tt.Frame()
			nuitest.SavePNG(t, filepath.Join(dir, name+"-"+strconv.Itoa(width)+".png"), tt.Image())
			tt.SetScale(1)
			tt.Frame()
		}
		a, tt := zhApp(t, "/deliverables", width)
		shot(tt, "default")
		pageStateOf(a).others = true
		frames(tt)
		shot(tt, "others")
		pageStateOf(a).others = false
		for _, f := range []string{"doc", "code", "image", "data", "web"} {
			pageStateOf(a).typeF = f
			frames(tt)
			shot(tt, "type-"+f)
		}
		pageStateOf(a).typeF = "all"
		pageStateOf(a).projectF = "paddock"
		frames(tt)
		shot(tt, "project")
		pageStateOf(a).projectF = "all"
		pageStateOf(a).convF = "a-lead"
		frames(tt)
		shot(tt, "conversation")
		pageStateOf(a).convF, pageStateOf(a).query = "all", "登录"
		frames(tt)
		shot(tt, "search")
		pageStateOf(a).query, pageStateOf(a).sortBy = "", "name"
		frames(tt)
		shot(tt, "sort-name")
		pageStateOf(a).sortBy = "time"
		frames(tt)
		if err := tt.RightClick("设计笔记"); err == nil {
			tt.Frame()
			shot(tt, "menu")
			tt.CloseMenu()
			tt.Frame()
		}
		if err := tt.RightClick("通行密钥威胁模型"); err == nil {
			tt.Frame()
			shot(tt, "menu-remote")
			tt.CloseMenu()
			tt.Frame()
		}
		if err := tt.Click("更多"); err == nil {
			tt.Frame()
			shot(tt, "menu-button")
			tt.CloseMenu()
			tt.Frame()
		}
		if err := tt.RightClick("设计笔记"); err == nil {
			tt.Frame()
			if err := tt.ChooseMenuItem("重命名…"); err == nil {
				frames(tt)
				shot(tt, "rename")
				tt.Key(0, ui.KeyEscape)
				frames(tt)
			}
		}
		_, tt = zhApp(t, "/deliverables/d-rollout", width)
		shot(tt, "missing")
		_, tt = zhApp(t, "/deliverables/d-proto", width)
		shot(tt, "html")
	}
}

func TestDeliverableCountMatchesDefaultPage(t *testing.T) {
	a, _ := zhApp(t, "/deliverables", 1440)
	task := client.Task{ID: "task"}
	w := &client.Workspace{Deliverables: []client.Deliverable{
		{ID: "document", TaskID: task.ID, Kind: "markdown", Presented: true},
		{ID: "patch", TaskID: task.ID, Kind: "diff", Presented: true},
		{ID: "removed", TaskID: task.ID, Kind: "markdown", Presented: true, Hidden: true},
		{ID: "tool-file", TaskID: task.ID, Kind: "image"},
		{ID: "tool-patch", TaskID: task.ID, Kind: "diff"},
		{ID: "unrelated", TaskID: "other", Kind: "markdown", Presented: true},
	}}
	var ids []string
	for _, d := range shown(a, w) {
		if d.TaskID == task.ID {
			ids = append(ids, d.ID)
		}
	}
	if want := []string{"document", "patch"}; !slices.Equal(ids, want) {
		t.Fatalf("default task deliverables = %v, want %v", ids, want)
	}
	if got := client.Summarize(w, task, time.Now()).Deliverables; got != len(ids) {
		t.Errorf("summary counts %d deliverables, page shows %d", got, len(ids))
	}
}

// Opened from a board card's count (?task=) the page lists that task's
// deliverables, as many as the card counts, whatever filter was left set.
func TestDeliverablesFromBoardTask(t *testing.T) {
	a, tt := zhApp(t, "/deliverables", 1440)
	pageStateOf(a).typeF = "image" // left over from an earlier visit
	a.Go("/deliverables?task=t-passkey")
	frames(tt)
	w := a.Workspace()
	var task client.Task
	for _, x := range w.Tasks {
		if x.ID == "t-passkey" {
			task = x
		}
	}
	got := shown(a, w)
	for _, d := range got {
		if d.TaskID != "t-passkey" {
			t.Errorf("%s of task %s shown", d.ID, d.TaskID)
		}
	}
	if want := client.Summarize(w, task, time.Now()).Deliverables; len(got) != want || want == 0 {
		t.Errorf("page shows %d, the board card counts %d", len(got), want)
	}
	if !tt.HasText(task.Title) {
		t.Errorf("no task chip %q: %q", task.Title, tt.Texts())
	}
	if err := tt.Click("显示所有任务"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	if pageStateOf(a).taskF != "" || a.Router.Query("task") != "" {
		t.Errorf("the chip's × did not clear the task filter")
	}
}

// A deliverable written several times keeps each version: the viewer's
// head picks one, says it is an earlier one, and goes back to the latest.
func TestDeliverableEarlierVersion(t *testing.T) {
	a, tt := zhApp(t, "/deliverables/d-shot", 1440)
	_ = a
	for range 3 {
		tt.Frame()
	}
	found := false
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "v2 · 最新") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no version choice: %q", tt.Texts())
	}
	if !strings.Contains(client.DeliverableRef(client.Deliverable{ID: "x", Version: 1, Latest: 2}), "@1") ||
		client.DeliverableRef(client.Deliverable{ID: "x", Version: 2, Latest: 2}) != "dlv:x" {
		t.Fatal("refs do not name the version")
	}
}
