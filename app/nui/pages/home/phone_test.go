package home

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/kit/grid"
)

func phoneHome(t *testing.T, secretary bool, layout []grid.Placement) (*nui.App, *ui.Tester) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	m := sample.New(false)
	m.SetSecretary(secretary)
	b := nui.NewSourceBackend(m, nui.Platform{OS: "ios", Phone: true, Sample: true, NoSampleChip: true, ShellVersion: "test"})
	if layout != nil {
		st := b.Settings()
		st.Overview = &nui.OverviewLayout{Phone: layout}
		b.SaveSettings(st)
	}
	a := nui.New(b, nui.Options{Start: "/home", Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	tt := ui.NewTester(a.PhoneView("/home"), 390, 844)
	for range 4 {
		tt.Frame()
	}
	return a, tt
}

// botLayout is a phone layout with the Secretary Bot in it (not in the
// default since 0.0.23: Edit adds it back).
var botLayout = []grid.Placement{{ID: "bot", Kind: "bot", X: 0, Y: 0, W: 2, H: 2}}

// A phone's Overview only shows (SPEC §11.2): no line to type in, the
// Secretary Bot's widget is what it said last, and a tap opens its
// conversation.
func TestPhoneOverviewHasNoComposer(t *testing.T) {
	a, tt := phoneHome(t, true, botLayout)
	if tt.HasText(nui.T("Say something, or assign a task…")) || tt.HasText(nui.T("Send")) {
		t.Errorf("the phone's Overview has a line to type in: %q", tt.Texts())
	}
	if botComposer(true, 2) || botComposer(true, 4) || !botComposer(false, 2) {
		t.Error("botComposer: a phone has none, a computer's two rows up has one")
	}
	if botLines(true, 4) != 3 || botLines(true, 2) != 3 {
		t.Error("a phone shows at most three lines of what the Bot said")
	}
	for _, pl := range defaultPhone() {
		if pl.Kind == "bot" {
			t.Errorf("the phone's default has the Bot: %+v", pl)
		}
	}
	if err := tt.Click(nui.T("Secretary Bot")); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	_ = a
}

// Off, the phone's Bot widget says in plain words what turning it on
// does (SPEC §11.2) over the way to turn it on; no "Not on" by the button
// that turns it on (没打开 by 打开).
func TestPhoneOverviewBotOff(t *testing.T) {
	_, tt := phoneHome(t, false, botLayout)
	if tt.HasText(nui.T("Not on")) {
		t.Errorf("Not on by its button: %q", tt.Texts())
	}
	if !tt.HasText(nui.T("It watches every team once it is on; it uses quota only then.")) {
		t.Errorf("the phone's off Bot does not say what turning it on does: %q", tt.Texts())
	}
	if tt.HasText(nui.T("Say something, or assign a task…")) {
		t.Error("the off Bot has a line to type in on a phone")
	}
}

// 1×1 widgets say their line whole, the quota's window reads right, and
// a long number is drawn smaller so it stays in its cell.
func TestPhoneOneByOneWording(t *testing.T) {
	_, tt := phoneHome(t, true, nil)
	nui.SetLang("zh")
	t.Cleanup(func() { nui.SetLang("en") })
	for range 3 {
		tt.Frame()
	}
	for _, bad := range []string{"剩 周窗口 · 最紧", "剩 5 小时窗口 · 最紧"} {
		if tt.HasText(bad) {
			t.Errorf("still %q", bad)
		}
	}
	if !tt.HasText("本周剩余 · 最紧") && !tt.HasText("5 小时剩余 · 最紧") {
		t.Errorf("no tightest window line in %q", tt.Texts())
	}
	if kit.StatSize("12345678") >= kit.StatSize("12345") || kit.StatSize("12345") >= kit.StatSize("12") {
		t.Error("a longer number is not drawn smaller")
	}
}

// The phone's Bot widget says its last reply as plain words, its list
// joined into the lines it has.
func TestPlainReply(t *testing.T) {
	got := plainReply("有两个 Agent 卡住了：\n\n- **前端**在等你允许 `npm install`\n- 方案 C 停了")
	if want := "有两个 Agent 卡住了： 前端在等你允许 npm install 方案 C 停了"; got != want {
		t.Errorf("plainReply = %q, want %q", got, want)
	}
}
