package home

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/kit/grid"
	"paddock/app/nui/nuitest"
)

func phoneHome(t *testing.T, secretary bool, lang string, layout []grid.Placement) (*nui.App, *ui.Tester) {
	t.Helper()
	m := sample.New(false)
	m.SetSecretary(secretary)
	a, _ := nuitest.App(t, m, lang, "/home", nui.Platform{OS: "ios", Phone: true, Sample: true, NoSampleChip: true, ShellVersion: "test"})
	if layout != nil {
		a.SaveSettings(func(s *nui.Settings) { s.Overview = &nui.OverviewLayout{Phone: layout} })
	}
	return a, nuitest.Window(t, a.PhoneView("/home"), 390, 844)
}

// botLayout is a phone layout with the Secretary Bot in it (not in the
// default since 0.0.23: Edit adds it back).
var botLayout = []grid.Placement{{ID: "bot", Kind: "bot", X: 0, Y: 0, W: 2, H: 2}}

// A phone's Overview only shows (SPEC §11.2): no line to type in, the
// Secretary Bot's widget is what it said last, and a tap on its title
// opens its conversation.
func TestPhoneOverviewHasNoComposer(t *testing.T) {
	a, tt := phoneHome(t, true, "en", botLayout)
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
	// The card has the title's name too, and only the title opens the
	// conversation.
	for _, n := range tt.AccessAll() {
		if n.Role == ui.RoleButton && n.Name == nui.T("Secretary Bot") {
			tt.ClickAt(n.Bounds.Center())
			break
		}
	}
	nuitest.Settle(tt)
	// The conversation's page is not in this package: the one that stands
	// for it names its path.
	nuitest.Want(t, tt, "/session "+a.Workspace().Secretary.Session)
}

// Off, the phone's Bot widget says in plain words what turning it on
// does (SPEC §11.2) over the way to turn it on; no "Not on" by the button
// that turns it on (没打开 by 打开).
func TestPhoneOverviewBotOff(t *testing.T) {
	_, tt := phoneHome(t, false, "en", botLayout)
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
	_, tt := phoneHome(t, true, "zh", nil)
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

// The phone's own layout is one screen between the bars on a phone 852 high
// and up, its tasks in two lines each, all of them; what is tapped is a
// finger high; a refresh with nothing new makes nothing.
func TestPhoneOverviewOneScreen(t *testing.T) {
	nuitest.SetLang(t, "zh") // before the sample is made: it speaks it
	for _, sz := range [][2]float32{{402, 874}, {393, 852}, {360, 874}} {
		m := sample.New(false)
		a, _ := nuitest.App(t, m, "zh", "/home", nui.Platform{OS: "ios", Phone: true, Sample: true, NoSampleChip: true, ShellVersion: "test"})
		tt := nuitest.Window(t, a.PhoneView("/home"), sz[0], sz[1])
		tt.SetInsets(62, 0, 84, 0) // the page draws its own title here: a bar's 48
		nuitest.Settle(tt)
		nuitest.Want(t, tt, "需要你", "额度", "Web 端通行密钥登录", "让额度测试通过", "CI 迁移到 arm64 运行器", "件等你")
		for _, e := range tt.AccessAll() {
			if e.Role != ui.RoleButton || e.Bounds.H == 0 || e.Name == nui.T("Edit") || e.Bounds.Y+e.Bounds.H >= sz[1]-84 {
				continue
			}
			if b := e.Bounds; b.H < nui.PhoneTap || b.X < 0 || b.X+b.W > sz[0] {
				t.Errorf("%v: %q is %v", sz, e.Name, b)
			}
		}
		was := tt.Stats().Made
		a.Refresh()
		nuitest.Settle(tt)
		if n := tt.Stats().Made - was; n != 0 {
			t.Errorf("a read with nothing new made %d elements", n)
		}
	}
	// Six rows between a 402 × 874 phone's bars.
	const bars = 62 + 48 + 84
	if h := phoneRowH(6, 874-bars); 6*h+5*gap+8 > 874-bars {
		t.Errorf("rows %v high do not fit", h)
	}
	if h := phoneRowH(6, 667-bars); h < 98 {
		t.Errorf("a small phone's rows are %v high, too low for their words", h)
	}
}

// The tile goes to all of what needs the person, on the Board.
func TestPhoneNeedsTile(t *testing.T) {
	_, tt := phoneHome(t, false, "en", nil)
	nuitest.Click(t, tt, "Needs you")
	nuitest.Want(t, tt, "Back", "Fetch stripe.com/pricing for reference")
}

// The phone's Bot widget says its last reply as plain words, its list
// joined into the lines it has.
func TestPlainReply(t *testing.T) {
	got := plainReply("有两个 Agent 卡住了：\n\n- **前端**在等你允许 `npm install`\n- 方案 C 停了")
	if want := "有两个 Agent 卡住了： 前端在等你允许 npm install 方案 C 停了"; got != want {
		t.Errorf("plainReply = %q, want %q", got, want)
	}
}
