package nui_test

// Overview mockups (PLAN-整修 2.3, 2026-12-12): three directions of the
// default Overview for the owner to choose from, as real nui code over the
// sample workspace, shot in Chinese at 1440 and 1000 and on a phone:
//
//	NUI_SHOTS=<dir> go test ./nui -run TestOverviewMockShots
//
// Test-only: the page "/ovmock" is registered by the test, nothing ships.
// Each piece here (mockCard, mockRow, the widgets' bodies) is meant to move
// into nui and pages/home once a direction is chosen.

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

func TestOverviewMockShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	nui.Register(nui.PageDef{Head: "ovmock", Title: "Overview", View: ovMockView})
	type size struct {
		name  string
		w, h  int
		phone bool
	}
	sizes := []size{{"1440", 1440, 960, false}, {"1000", 1000, 960, false}, {"phone", 390, 1900, true}}
	for _, d := range []string{"a", "b", "c"} {
		for _, acc := range []string{"sample", "acc5"} {
			for _, sz := range sizes {
				name := fmt.Sprintf("%s-%s-%s", d, acc, sz.name)
				t.Run(name, func(t *testing.T) {
					path := fmt.Sprintf("/ovmock?d=%s&acc=%s&h=%d", d, acc, sz.h)
					// The sample's words in Chinese: the language is set before
					// the mock is made.
					client.SetLanguage("zh", false)
					t.Cleanup(func() { client.SetLanguage("en", true) })
					m := client.NewMock(false)
					m.SetSecretary(true)
					b := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test", SystemLanguage: "zh"})
					t.Cleanup(func() { b.Close() })
					a := nui.New(b, nui.Options{Start: path, Sync: true})
					t.Cleanup(a.Close)
					view := a.View
					if sz.phone {
						view = a.PhoneView(path)
					}
					tt := ui.NewTesterWith(view, sz.w, sz.h, ui.TesterOptions{})
					tt.SetScale(2)
					for range 5 {
						tt.Frame()
					}
					shot(t, tt, filepath.Join(dir, name+".png"))
				})
			}
		}
	}
}

// ── the mock workspace ─────────────────────────────────────

// ovMockWorkspace is the sample workspace with what the owner's has:
// several sub-agents of one kind under a lead (Explore·2…5), and, for
// acc5, only the five subscription accounts with 5-hour and weekly
// windows.
func ovMockWorkspace(w *client.Workspace, acc string) *client.Workspace {
	x := *w
	x.Agents = slices.Clone(w.Agents)
	now := time.Now()
	for i, what := range []string{"读 internal/auth/session.go", "搜 WebAuthn 回调", "读 web/src/routes/signin", "对比 passkey 库"} {
		x.Agents = append(x.Agents, client.Agent{ID: fmt.Sprintf("a-explore-%d", i+2), TaskID: "t-passkey", ParentID: "a-lead",
			Name: "探索代码", Role: client.RoleSubagent, Program: "claude", ProgramName: "Claude Code", Status: client.StatusRunning,
			Activity: what, Started: now.Add(-time.Duration(i+2) * time.Minute)})
	}
	if acc == "acc5" {
		// Like the owner's pool: five subscription accounts named by
		// their email, 5-hour and weekly windows each.
		x.Accounts = nil
		for i, a := range []struct {
			label, plan, kind string
			used5, usedW      float64
		}{
			{"dev.main@example.com", "Max 20×", "claude", 81, 54},
			{"dev.second@example.com", "Max 5×", "claude", 12, 93},
			{"team.ops@example.com", "Pro", "codex", 40, 35},
			{"research.lab@example.com", "Plus", "codex", 66, 20},
			{"night.batch@example.com", "Max 5×", "claude", 3, 8},
		} {
			x.Accounts = append(x.Accounts, client.Account{ID: fmt.Sprintf("%s/acc%d", a.kind, i), Provider: a.kind, Kind: a.kind,
				Label: a.label, Plan: a.plan, Category: "subscription", Windows: []client.QuotaWindow{
					{Kind: "5h", UsedPercent: a.used5, ResetAt: now.Add(time.Duration(i+1) * 47 * time.Minute)},
					{Kind: "week", UsedPercent: a.usedW, ResetAt: now.Add(time.Duration(i+2) * 26 * time.Hour)},
				}})
		}
	}
	return &x
}

// ── the view ───────────────────────────────────────────────

func ovMockView(c *ui.Context, p *nui.Page) {
	w0 := p.Workspace()
	if w0 == nil {
		nui.Loading(c)
		return
	}
	w := ovMockWorkspace(w0, p.Query("acc"))
	h, _ := strconv.Atoi(p.Query("h"))
	cols := nui.GridColumns(cmp.Or(nui.WindowRoom(), nui.PageRoom()+300), p.Phone)
	botH := float32(max(400, h-150))
	switch p.Query("d") {
	case "b":
		ovDirectionB(c, p, w, cols, botH)
	case "c":
		ovDirectionC(c, p, w, cols, botH)
	default:
		ovDirectionA(c, p, w, cols, botH)
	}
}

// ovColumns lays out columns of widgets: at three, as given; at two the
// first stays and the others stack; at one, phone order is the caller's.
func ovColumns(c *ui.Context, cols [][]func()) {
	ui.Row(c).Gap(14).AlignItems(ui.Stretch).Children(func() {
		for i, col := range cols {
			ui.Column(c.Key(fmt.Sprint("col", i))).Gap(14).Grow(1).Width(0).MinWidth(0).Children(func() {
				for _, f := range col {
					f()
				}
			})
		}
	})
}

// fold puts three columns into n (two: the second and third stacked).
func fold(n int, three [][]func(), phone []func()) [][]func() {
	switch n {
	case 1:
		return [][]func(){phone}
	case 2:
		return [][]func(){three[0], append(slices.Clone(three[1]), three[2]...)}
	}
	return three
}

// Direction A — the plan as written, one card language: Bot fills the
// left column; Needs you (actionable rows), Running (grouped), Org tree in
// the middle; Quota (one line an account), Requests, Planned on the right.
func ovDirectionA(c *ui.Context, p *nui.Page, w *client.Workspace, n int, botH float32) {
	bot := func() { ovBotCard(c.Key("bot"), p, w, n > 1, botH, false) }
	att := func() { ovNeedsCard(c.Key("att"), p, w, 5, false) }
	run := func() { ovRunningCard(c.Key("run"), p, w) }
	org := func() { ovOrgCard(c.Key("org"), p, w) }
	quo := func() { ovQuotaLinesCard(c.Key("quo"), p, w) }
	rte := func() { ovRoutesCard(c.Key("rte"), p, w) }
	pln := func() { ovPlannedCard(c.Key("pln"), p, w) }
	ovColumns(c, fold(n, [][]func(){{bot}, {att, run, org}, {quo, rte, pln}}, []func(){att, bot, run, quo, rte, pln, org}))
}

// Direction B — the Bot is the briefing: the left column is its feed, and
// what needs you arrives there grouped by agent with batch actions; the
// middle is one "Teams" tree (running and organization merged); the right
// is the quota pool in one line with the accounts folded, then requests and
// what's planned.
func ovDirectionB(c *ui.Context, p *nui.Page, w *client.Workspace, n int, botH float32) {
	bot := func() { ovBotCard(c.Key("bot"), p, w, n > 1, botH, true) }
	team := func() { ovTeamsCard(c.Key("team"), p, w) }
	pool := func() { ovPoolCard(c.Key("pool"), p, w) }
	rte := func() { ovRoutesCard(c.Key("rte"), p, w) }
	pln := func() { ovPlannedCard(c.Key("pln"), p, w) }
	ovColumns(c, fold(n, [][]func(){{bot}, {team}, {pool, rte, pln}}, []func(){bot, team, pool, rte, pln}))
}

// Direction C — a status strip on top (four tiles, each a door to its
// page), the Bot under it on the left; Needs you grouped by agent and the
// running tasks in the middle; quota tiles (an account a tile, two bars),
// requests and the org tree on the right.
func ovDirectionC(c *ui.Context, p *nui.Page, w *client.Workspace, n int, botH float32) {
	ui.Column(c).Gap(14).Children(func() {
		ovStrip(c.Key("strip"), p, w, n)
		bot := func() { ovBotCard(c.Key("bot"), p, w, n > 1, botH-96, false) }
		att := func() { ovNeedsCard(c.Key("att"), p, w, 6, true) }
		run := func() { ovRunningCard(c.Key("run"), p, w) }
		quo := func() { ovQuotaTilesCard(c.Key("quo"), p, w) }
		rte := func() { ovRoutesCard(c.Key("rte"), p, w) }
		org := func() { ovOrgCard(c.Key("org"), p, w) }
		ovColumns(c, fold(n, [][]func(){{bot}, {att, run}, {quo, rte, org}}, []func(){att, bot, run, quo, rte, org}))
	})
}

// ── the shared card and row ─────────────────────────────────

// mockCard is every widget's shell: frost card, one header (title, count,
// a chevron; the whole header opens the widget's page), the body, and an
// optional footer line. Same padding, gaps and title size everywhere.
func mockCard(c *ui.Context, p *nui.Page, title string, count int, tone nui.Tone, route string, body func()) ui.Element {
	k := nui.Tok(c)
	card := nui.Card(c).Padding(6, 6, 10, 6).Gap(2).MinWidth(0)
	card.Children(func() {
		h := ui.ButtonBase(c).Row().Gap(8).Padding(8, 10).Radius(nui.RTile).AlignItems(ui.Center).MinWidth(0)
		if h.Hovered() {
			h.Background(k.Hover)
		}
		h.Children(func() {
			ui.Text(c, title).FontSize(14.5).FontWeight(650).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0)
			if count > 0 {
				mockBadge(c, count, tone)
			}
			ui.Spacer(c)
			nui.Icon(c, "forward", 13).TextColor(k.Text3)
		})
		if h.Clicked() && route != "" {
			p.Go(route)
		}
		ui.Column(c).Gap(0).Padding(0, 4).MinWidth(0).Grow(1).Children(body)
	})
	return card
}

func mockBadge(c *ui.Context, n int, tone nui.Tone) {
	ui.Row(c).Height(18).MinWidth(18).Padding(0, 6).Radius(9).Background(nui.ToneBG(c, tone)).Justify(ui.Center).AlignItems(ui.Center).Shrink(0).
		Children(func() {
			ui.Text(c, fmt.Sprint(n)).FontSize(nui.FS2xs).FontWeight(650).TextColor(nui.ToneFG(c, tone))
		})
}

// mockRow is every widget's row: a lead (dot or icon), a title and one
// line under it, and what to do at the end. 2 lines, ~46 high; a click on
// the row opens what it is about.
func mockRow(c *ui.Context, p *nui.Page, lead func(), title, sub, route string, trail func()) {
	k := nui.Tok(c)
	r := ui.ButtonBase(c).Row().Gap(10).Padding(7, 6).Radius(nui.RTile).AlignItems(ui.Center).MinWidth(0)
	if r.Hovered() {
		r.Background(k.Hover)
	}
	r.Children(func() {
		ui.Box(c).Width(18).Center().Shrink(0).Children(lead)
		ui.Column(c).Gap(1).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, title).FontSize(nui.FSSm).FontWeight(550).TextColor(k.Text).SingleLine().Tooltip(title)
			if sub != "" {
				ui.Text(c, sub).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Tooltip(sub)
			}
		})
		if trail != nil {
			ui.Row(c).Gap(4).Shrink(0).AlignItems(ui.Center).Children(trail)
		}
	})
	if r.Clicked() && route != "" {
		p.Go(route)
	}
}

// mockMore is a card's last line: "还有 N 条", in the accent.
func mockMore(c *ui.Context, p *nui.Page, label, route string) {
	if nui.Btn(c, label, "", nui.BtnGhost, nui.BtnSm).AlignSelf(ui.Start).TextColor(nui.Tok(c).Accent).Clicked() {
		p.Go(route)
	}
}

// mockEmpty: one sentence and where to go, never an empty box.
func mockEmpty(c *ui.Context, p *nui.Page, icon, say, action, route string) {
	k := nui.Tok(c)
	ui.Row(c).Gap(10).Padding(10, 6).AlignItems(ui.Center).Children(func() {
		nui.Icon(c, icon, 16).TextColor(k.Text3)
		ui.Text(c, say).FontSize(nui.FSSm).TextColor(k.Text2).Grow(1)
		if action != "" && nui.Btn(c, action, "", nui.BtnDefault, nui.BtnSm).Clicked() {
			p.Go(route)
		}
	})
}

func mockIcon(c *ui.Context, name string, color ui.Color) { nui.Icon(c, name, 15).TextColor(color) }

// ── Secretary Bot ──────────────────────────────────────────

// ovBotCard is the Bot taking a column: its last messages, a proposal,
// quick asks and its line at the foot. briefing (direction B) puts what
// needs the person into its feed, grouped by agent.
func ovBotCard(c *ui.Context, p *nui.Page, w *client.Workspace, column bool, minH float32, briefing bool) {
	k := nui.Tok(c)
	route := "/session/secretary"
	card := nui.Card(c).Padding(6, 6, 12, 6).Gap(8).MinWidth(0)
	if column {
		card.Height(minH).Shrink(0)
	}
	card.Children(func() {
		h := ui.ButtonBase(c).Row().Gap(8).Padding(8, 10).Radius(nui.RTile).AlignItems(ui.Center)
		if h.Hovered() {
			h.Background(k.Hover)
		}
		h.Children(func() {
			nui.Icon(c, "bubble", 16).TextColor(k.Accent)
			ui.Text(c, "秘书 Bot").FontSize(14.5).FontWeight(650).TextColor(k.Text)
			nui.Status(c, client.StatusRunning, "在看 3 个团队")
			ui.Spacer(c)
			nui.Icon(c, "forward", 13).TextColor(k.Text3)
		})
		if h.Clicked() {
			p.Go(route)
		}
		feed := ui.Column(c).Gap(10).Padding(0, 6).MinWidth(0)
		if column {
			feed.Grow(1).MinHeight(0).Clip()
		}
		feed.Children(func() {
			bubble := func(who, at, text string, mine bool) {
				ui.Column(c.Key(at + text)).Gap(3).MinWidth(0).AlignItems(map[bool]ui.Align{true: ui.End, false: ui.Start}[mine]).Children(func() {
					ui.Text(c, who+" · "+at).FontSize(nui.FS2xs).TextColor(k.Text3)
					b := ui.Column(c).Padding(8, 11).Radius(nui.RTile).MaxWidth(520)
					if mine {
						b.Background(k.AccentSoft)
					} else {
						b.Background(k.Well)
					}
					b.Children(func() { ui.Text(c, text).FontSize(nui.FSSm).TextColor(k.Text).Wrap() })
				})
			}
			bubble("你", "09:12", "周五前把登录页做完，测试要过。", true)
			bubble("秘书", "09:12", "好的。已建事件「通行密钥登录上线」，截止周五 18:00，交给 Web 端通行密钥登录团队（主控 + 后端 + 登录页）。", false)
			if briefing {
				bubble("秘书", "10:40", "简报：3 个团队在跑。8 条审批等你，其中 1 条删除操作要你亲自看；定价页 C 的 Kimi 周额度用完了，已排队。", false)
				ovNeedsGrouped(c.Key("brief-needs"), p, w, 3)
			} else {
				bubble("秘书", "10:40", "登录页想执行 npm install @simplewebauthn/browser@13。依赖来自官方源，我建议允许。", false)
				ovProposal(c.Key("prop"), "允许 登录页 执行 npm install？", "npm install @simplewebauthn/browser@13", "允许", "拒绝")
			}
			if column {
				ui.Spacer(c)
			}
			ui.Row(c).Gap(6).Wrap().Children(func() {
				for _, q := range []string{"今天进展怎样", "哪些要我决定", "额度够到周五吗"} {
					nui.Btn(c.Key(q), q, "", nui.BtnDefault, nui.BtnSm)
				}
			})
		})
		ui.Row(c).Gap(8).Padding(0, 6).Children(func() {
			s := ""
			nui.TextBox(c, &s, "说一句，或派个任务…").Grow(1).MinWidth(0)
			nui.Btn(c, "发送", "", nui.BtnPrimary, nui.BtnMd)
		})
	})
}

func ovProposal(c *ui.Context, title, detail, yes, no string) {
	k := nui.Tok(c)
	ui.Column(c).Gap(8).Padding(10, 12).Radius(nui.RTile).Border(1, k.AccentLine).Background(k.AccentSoft.Alpha(.5)).Children(func() {
		ui.Text(c, title).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text)
		nui.MonoText(c, detail).FontSize(nui.FSXs).TextColor(k.Text2).SingleLine()
		ui.Row(c).Gap(6).Children(func() {
			nui.Btn(c, yes, "", nui.BtnPrimary, nui.BtnSm)
			nui.Btn(c, no, "", nui.BtnDefault, nui.BtnSm)
		})
	})
}

// ── Needs you ──────────────────────────────────────────────

// attIcon is what an item asks, as an icon and its color.
func attIcon(c *ui.Context, it client.AttentionItem) (string, ui.Color) {
	k := nui.Tok(c)
	switch {
	case it.Kind == client.AttentionBlocked:
		return "stop", k.Red
	case it.Kind == client.AttentionReview:
		return "check", k.Green
	case it.Kind == client.AttentionDeadlineRisk:
		return "clock", k.Orange
	case it.SubKind == "delete":
		return "trash", k.Red
	case it.SubKind == "execute":
		return "terminal", k.Orange
	case it.SubKind == "edit":
		return "rename", k.Orange
	case it.SubKind == "fetch":
		return "globe", k.Orange
	case it.SubKind == "question":
		return "bubble", k.Accent
	case it.SubKind == "mode":
		return "lock", k.Orange
	}
	return "magnifyingglass", k.Text2
}

// attActions are what the row lets the person do at once.
func attActions(c *ui.Context, it client.AttentionItem) {
	switch {
	case it.Kind == client.AttentionApproval && it.SubKind == "question":
		nui.Btn(c, "回答", "", nui.BtnDefault, nui.BtnSm)
	case it.Kind == client.AttentionApproval:
		nui.Btn(c, "允许", "", nui.BtnDefault, nui.BtnSm)
		nui.IconBtn(c, "xmark", "拒绝", 13)
	case it.Kind == client.AttentionReview:
		nui.Btn(c, "验收", "", nui.BtnDefault, nui.BtnSm)
	default:
		nui.Btn(c, "处理", "", nui.BtnDefault, nui.BtnSm)
	}
}

// attSub is the line under an item: who asks, the command, the project.
func attSub(it client.AttentionItem, withAgent bool) string {
	var parts []string
	if withAgent && it.Agent != "" && it.Agent != it.Title {
		parts = append(parts, it.Agent)
	}
	if it.Detail != "" && it.Detail != "ready for review" {
		parts = append(parts, it.Detail)
	} else if it.Kind == client.AttentionReview {
		parts = append(parts, "交上来了，等你验收")
	}
	if it.ProjectName != "" {
		parts = append(parts, it.ProjectName)
	}
	return strings.Join(parts, " · ")
}

func attRoute(it client.AttentionItem) string {
	if it.SessionID != "" {
		return "/session/" + it.SessionID
	}
	return "/board?attention=1"
}

// attOrder puts the risky first: blocked, deletes, then the rest.
func attOrder(w *client.Workspace) []client.AttentionItem {
	items := slices.Clone(w.Attention)
	rank := func(it client.AttentionItem) int {
		switch {
		case it.Kind == client.AttentionBlocked:
			return 0
		case it.SubKind == "delete" || it.HighRisk:
			return 1
		case it.Kind == client.AttentionApproval:
			return 2
		}
		return 3
	}
	slices.SortStableFunc(items, func(a, b client.AttentionItem) int { return rank(a) - rank(b) })
	return items
}

func ovNeedsCard(c *ui.Context, p *nui.Page, w *client.Workspace, limit int, grouped bool) {
	mockCard(c, p, "需要你", len(w.Attention), nui.ToneWarn, "/board?attention=1", func() {
		if len(w.Attention) == 0 {
			mockEmpty(c, p, "check", "没有等你的事。", "", "")
			return
		}
		if grouped {
			ovNeedsGrouped(c, p, w, limit)
			return
		}
		items := attOrder(w)
		for _, it := range items[:min(limit, len(items))] {
			icon, col := attIcon(c, it)
			mockRow(c.Key(it.ID), p, func() { mockIcon(c, icon, col) }, it.Title, attSub(it, true), attRoute(it), func() { attActions(c, it) })
		}
		if len(items) > limit {
			mockMore(c, p, fmt.Sprintf("还有 %d 条 · 全部处理", len(items)-limit), "/board?attention=1")
		}
	})
}

// ovNeedsGrouped is what needs the person by agent: the agent, how many,
// "全部允许" when all are plain approvals; its first items under it.
func ovNeedsGrouped(c *ui.Context, p *nui.Page, w *client.Workspace, limit int) {
	k := nui.Tok(c)
	type group struct {
		agent, session string
		items          []client.AttentionItem
	}
	var groups []*group
	for _, it := range attOrder(w) {
		key := cmp.Or(it.SessionID, it.Agent)
		i := slices.IndexFunc(groups, func(g *group) bool { return g.session == key })
		if i < 0 {
			groups = append(groups, &group{agent: cmp.Or(it.Agent, it.ProjectName), session: key})
			i = len(groups) - 1
		}
		groups[i].items = append(groups[i].items, it)
	}
	shown := 0
	ui.Column(c).Gap(6).MinWidth(0).Children(func() {
		for _, g := range groups {
			if shown >= limit {
				break
			}
			shown++
			ui.Column(c.Key(g.session)).Gap(0).Padding(4, 4).Radius(nui.RTile).Background(k.Well.Alpha(.5)).MinWidth(0).Children(func() {
				ui.Row(c).Gap(8).Padding(4, 6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, g.agent).FontSize(nui.FSSm).FontWeight(650).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0)
					ui.Text(c, fmt.Sprintf("%d 项", len(g.items))).FontSize(nui.FSXs).TextColor(k.Text3)
					ui.Spacer(c)
					plain := !slices.ContainsFunc(g.items, func(it client.AttentionItem) bool {
						return it.Kind != client.AttentionApproval || it.SubKind == "question" || it.SubKind == "delete"
					})
					if len(g.items) > 1 && plain {
						nui.Btn(c, "全部允许", "", nui.BtnDefault, nui.BtnSm)
					}
				})
				for _, it := range g.items[:min(2, len(g.items))] {
					icon, col := attIcon(c, it)
					mockRow(c.Key(it.ID), p, func() { mockIcon(c, icon, col) }, it.Title, attSub(it, false), attRoute(it), func() { attActions(c, it) })
				}
				if len(g.items) > 2 {
					ui.Text(c, fmt.Sprintf("还有 %d 项", len(g.items)-2)).FontSize(nui.FSXs).TextColor(k.Accent).Padding(2, 34)
				}
			})
		}
		if len(groups) > shown {
			mockMore(c, p, fmt.Sprintf("还有 %d 个 Agent 在等你", len(groups)-shown), "/board?attention=1")
		}
	})
}

// ── Running and the organization ───────────────────────────

func activeOv(a client.Agent) bool {
	return a.Status == client.StatusRunning || a.Status == client.StatusWaiting || a.Status == "stuck" || a.Status == client.StatusError
}

// kidsOf are an agent's members, those of one name folded together
// (Explore·2…5 are one line "探索代码 ×5").
type kid struct {
	agent client.Agent
	n     int
	doing []string
}

func kidsOf(w *client.Workspace, parent string, activeOnly bool) []kid {
	var out []kid
	for _, a := range w.Agents {
		if a.ParentID != parent || a.Role == client.RoleAdvisor || (activeOnly && !activeOv(a)) {
			continue
		}
		if i := slices.IndexFunc(out, func(k kid) bool { return k.agent.Name == a.Name && a.Role == client.RoleSubagent }); i >= 0 {
			out[i].n++
			out[i].doing = append(out[i].doing, a.Activity)
			if activeOv(a) && !activeOv(out[i].agent) {
				out[i].agent = a
			}
			continue
		}
		out = append(out, kid{agent: a, n: 1, doing: []string{a.Activity}})
	}
	return out
}

func agentByID(w *client.Workspace, id string) (client.Agent, bool) {
	i := slices.IndexFunc(w.Agents, func(a client.Agent) bool { return a.ID == id })
	if i < 0 {
		return client.Agent{}, false
	}
	return w.Agents[i], true
}

func activeTasks(w *client.Workspace) []client.Task {
	var out []client.Task
	for _, t := range w.Tasks {
		if slices.ContainsFunc(w.Agents, func(a client.Agent) bool { return a.TaskID == t.ID && activeOv(a) }) {
			out = append(out, t)
		}
	}
	return out
}

func kidLabel(k kid) string {
	if k.n > 1 {
		return fmt.Sprintf("%s ×%d", k.agent.Name, k.n)
	}
	return k.agent.Name
}

func kidDoing(k kid) string {
	if k.n > 1 {
		return strings.Join(k.doing[:min(2, len(k.doing))], "；") + "…"
	}
	return k.agent.Activity
}

// ovRunningCard is the running tasks: a task a block (title, its lead and
// what it does), its working members under it, sub-agents of one kind as
// one line.
func ovRunningCard(c *ui.Context, p *nui.Page, w *client.Workspace) {
	tasks := activeTasks(w)
	n := 0
	for _, a := range w.Agents {
		if activeOv(a) {
			n++
		}
	}
	mockCard(c, p, "进行中", len(tasks), nui.ToneOK, "/board", func() {
		if len(tasks) == 0 {
			mockEmpty(c, p, "play", "没有在跑的任务。", "新建任务", "/new")
			return
		}
		k := nui.Tok(c)
		for _, t := range tasks[:min(3, len(tasks))] {
			lead, _ := agentByID(w, t.Lead)
			ui.Column(c.Key(t.ID)).Gap(0).MinWidth(0).Children(func() {
				mockRow(c, p, func() { nui.AgentDot(c, lead, 8) }, t.Title, lead.Name+" · "+lead.Activity, "/session/"+lead.ID, nil)
				for _, kd := range kidsOf(w, lead.ID, true) {
					ui.Row(c.Key(kd.agent.ID)).PaddingLeft(22).MinWidth(0).Children(func() {
						ui.Box(c).Width(1).Background(k.Hairline).Shrink(0).AlignSelf(ui.Stretch)
						ui.Column(c).Grow(1).MinWidth(0).Children(func() {
							mockRow(c, p, func() { nui.AgentDot(c, kd.agent, 7) }, kidLabel(kd), kidDoing(kd), "/session/"+kd.agent.ID, nil)
						})
					})
				}
			})
		}
		if len(tasks) > 3 {
			mockMore(c, p, fmt.Sprintf("还有 %d 个任务", len(tasks)-3), "/board")
		}
	})
}

// ovOrgCard is the organization as a compact tree: who leads whom, a dot
// for each, no canvas.
func ovOrgCard(c *ui.Context, p *nui.Page, w *client.Workspace) {
	tasks := activeTasks(w)
	mockCard(c, p, "Agent 组织结构", 0, nui.ToneGray, "/board?view=graph", func() {
		k := nui.Tok(c)
		for _, t := range tasks[:min(2, len(tasks))] {
			lead, _ := agentByID(w, t.Lead)
			ui.Column(c.Key(t.ID)).Gap(4).Padding(6, 6).MinWidth(0).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					nui.Icon(c, "folder", 12).TextColor(k.Text3)
					ui.Text(c, t.Title).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
				})
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					nui.AgentDot(c, lead, 8)
					ui.Text(c, lead.Name).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text)
					if lead.Name != "主控" {
						nui.Chip(c, "", "主控")
					}
				})
				ui.Row(c).Gap(6).Wrap().PaddingLeft(14).Children(func() {
					for _, kd := range kidsOf(w, lead.ID, false) {
						ui.Row(c.Key(kd.agent.ID)).Gap(5).Padding(3, 8).Radius(999).Border(1, k.Hairline).AlignItems(ui.Center).Children(func() {
							nui.AgentDot(c, kd.agent, 7)
							ui.Text(c, kidLabel(kd)).FontSize(nui.FSXs).TextColor(k.Text2).SingleLine()
						})
					}
				})
			})
		}
		if len(tasks) > 2 {
			mockMore(c, p, fmt.Sprintf("+%d 个团队", len(tasks)-2), "/board?view=graph")
		}
	})
}

// ovTeamsCard (direction B) is running and the organization as one tree:
// task, lead and what it does, members with theirs.
func ovTeamsCard(c *ui.Context, p *nui.Page, w *client.Workspace) {
	tasks := activeTasks(w)
	mockCard(c, p, "团队", len(tasks), nui.ToneOK, "/board", func() {
		k := nui.Tok(c)
		for i, t := range tasks {
			lead, _ := agentByID(w, t.Lead)
			if i > 0 {
				ui.Box(c.Key("sep"+t.ID)).Height(1).Background(k.Hairline).Margin(6, 6)
			}
			ui.Column(c.Key(t.ID)).Gap(0).MinWidth(0).Children(func() {
				ui.Row(c).Gap(6).Padding(6, 6, 0, 6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, t.Title).FontSize(nui.FSSm).FontWeight(650).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0)
					ui.Spacer(c)
					tone := nui.ToneOK
					label := "运行中"
					if slices.ContainsFunc(w.Attention, func(it client.AttentionItem) bool { return it.TaskID == t.ID || agentInTask(w, it.SessionID, t.ID) }) {
						tone, label = nui.ToneWarn, "等你"
					}
					nui.Pill(c, label, tone)
				})
				mockRow(c, p, func() { nui.AgentDot(c, lead, 8) }, leadLabel(lead.Name), lead.Activity, "/session/"+lead.ID, nil)
				for _, kd := range kidsOf(w, lead.ID, false) {
					ui.Row(c.Key(kd.agent.ID)).PaddingLeft(22).MinWidth(0).Children(func() {
						ui.Box(c).Width(1).Background(k.Hairline).Shrink(0).AlignSelf(ui.Stretch)
						ui.Column(c).Grow(1).MinWidth(0).Children(func() {
							mockRow(c, p, func() { nui.AgentDot(c, kd.agent, 7) }, kidLabel(kd), kidDoing(kd), "/session/"+kd.agent.ID, nil)
						})
					})
				}
			})
		}
	})
}

func agentInTask(w *client.Workspace, session, task string) bool {
	a, ok := agentByID(w, session)
	return ok && a.TaskID == task
}

// ── Quota ──────────────────────────────────────────────────

// win is what is left of an account's 5-hour or weekly window (-1: none).
func win(a client.Account, kind string) (int, time.Time) {
	now := time.Now()
	for _, q := range a.Windows {
		if q.Scope != "" {
			continue
		}
		if q.Kind == kind || (kind == "week" && q.Kind == "weekly") {
			q = q.Current(now)
			return max(0, 100-int(q.UsedPercent+0.5)), q.ResetAt
		}
	}
	return -1, time.Time{}
}

func quotaAccounts(w *client.Workspace) []client.Account {
	return slices.DeleteFunc(slices.Clone(w.Accounts), func(a client.Account) bool {
		l5, _ := win(a, "5h")
		lw, _ := win(a, "week")
		return l5 < 0 && lw < 0
	})
}

func leftTone(c *ui.Context, left int) ui.Color {
	k := nui.Tok(c)
	switch {
	case left <= 10:
		return k.Red
	case left <= 30:
		return k.Orange
	}
	return k.Accent.Mix(k.Text, .2)
}

// meter is one window: its name, a short bar, the percent; tight says it
// is the account's tightest (bold, colored).
func meter(c *ui.Context, name string, left int, tight bool, w float32) {
	k := nui.Tok(c)
	m := ui.Row(c).Gap(6).AlignItems(ui.Center)
	if w > 0 {
		m.Width(w).Shrink(0)
	} else {
		m.Grow(1).MinWidth(0)
	}
	m.Children(func() {
		ui.Text(c, name).FontSize(nui.FSXs).TextColor(k.Text3).Width(16).Shrink(0)
		if left < 0 {
			ui.Text(c, "—").FontSize(nui.FSXs).TextColor(k.Text3)
			return
		}
		nui.FillBar(c, float32(left)/100, leftTone(c, left), 5).Grow(1).MinWidth(20)
		t := ui.Text(c, fmt.Sprintf("%d%%", left)).FontSize(nui.FSXs).Width(34).TextAlign(ui.End).Shrink(0)
		if tight {
			t.FontWeight(700).TextColor(leftTone(c, left))
		} else {
			t.TextColor(k.Text2)
		}
	})
}

// ovQuotaLinesCard (A): one line an account: name and plan, 5h and week
// side by side, the tighter one emphasised; the whole card opens Quota.
func ovQuotaLinesCard(c *ui.Context, p *nui.Page, w *client.Workspace) {
	accs := quotaAccounts(w)
	mockCard(c, p, "额度", 0, nui.ToneGray, "/quotas", func() {
		k := nui.Tok(c)
		if len(accs) == 0 {
			mockEmpty(c, p, "gauge", "还没有带额度的账号。", "添加账号", "/routing")
			return
		}
		for _, a := range accs[:min(6, len(accs))] {
			l5, _ := win(a, "5h")
			lw, rw := win(a, "week")
			r := ui.ButtonBase(c.Key(a.ID)).Row().Gap(10).Padding(6, 6).Radius(nui.RTile).AlignItems(ui.Center).MinWidth(0)
			if r.Hovered() {
				r.Background(k.Hover)
			}
			r.Children(func() {
				ui.Column(c).Gap(0).Grow(1).MinWidth(0).Children(func() {
					ui.Text(c, a.Label).FontSize(nui.FSSm).FontWeight(550).TextColor(k.Text).SingleLine()
					sub := a.Plan
					if lw >= 0 && lw <= 10 && !rw.IsZero() {
						sub = nui.ResetText(rw)
					}
					ui.Text(c, sub).FontSize(nui.FS2xs).TextColor(k.Text3).SingleLine()
				})
				tight5 := l5 >= 0 && (lw < 0 || l5 <= lw)
				meter(c, "5h", l5, tight5, 96)
				meter(c, "周", lw, !tight5 && lw >= 0, 96)
			})
			if r.Clicked() {
				p.Go("/quotas")
			}
		}
		if len(accs) > 6 {
			mockMore(c, p, fmt.Sprintf("还有 %d 个账号", len(accs)-6), "/quotas")
		}
	})
}

// ovPoolCard (B): the pool in one line (what is left across it, the
// tightest account named), the accounts folded into a strip of dots.
func ovPoolCard(c *ui.Context, p *nui.Page, w *client.Workspace) {
	accs := quotaAccounts(w)
	mockCard(c, p, "额度池", 0, nui.ToneGray, "/quotas", func() {
		k := nui.Tok(c)
		sum5, n5, sumW, nW := 0, 0, 0, 0
		tight, tightLeft, tightName := client.Account{}, 101, ""
		for _, a := range accs {
			if l, _ := win(a, "5h"); l >= 0 {
				sum5 += l
				n5++
				if l < tightLeft {
					tight, tightLeft, tightName = a, l, "5h"
				}
			}
			if l, _ := win(a, "week"); l >= 0 {
				sumW += l
				nW++
				if l < tightLeft {
					tight, tightLeft, tightName = a, l, "周"
				}
			}
		}
		big := func(label string, sum, n int) {
			ui.Column(c).Gap(2).Grow(1).Width(0).Children(func() {
				ui.Text(c, label).FontSize(nui.FSXs).TextColor(k.Text3)
				v := "—"
				if n > 0 {
					v = fmt.Sprintf("%d%%", sum/n)
				}
				ui.Text(c, v).FontSize(24).FontWeight(700).TextColor(k.Text)
				if n > 0 {
					nui.FillBar(c, float32(sum/n)/100, leftTone(c, sum/n), 5)
				}
			})
		}
		ui.Row(c).Gap(18).Padding(4, 6).Children(func() {
			big("5 小时 · 平均剩余", sum5, n5)
			big("本周 · 平均剩余", sumW, nW)
		})
		if tightLeft <= 30 {
			ui.Row(c).Gap(8).Margin(6, 6, 2, 6).Padding(7, 10).Radius(nui.RTile).Background(k.OrangeBG).AlignItems(ui.Center).Children(func() {
				nui.Icon(c, "gauge", 13).TextColor(k.OrangeFG)
				ui.Text(c, fmt.Sprintf("%s %s 只剩 %d%%", tight.Label, tightName, tightLeft)).FontSize(nui.FSXs).FontWeight(600).TextColor(k.OrangeFG).Grow(1).SingleLine()
				_, rw := win(tight, map[string]string{"5h": "5h", "周": "week"}[tightName])
				ui.Text(c, nui.ResetText(rw)).FontSize(nui.FS2xs).TextColor(k.OrangeFG)
			})
		}
		ui.Row(c).Gap(6).Padding(8, 6, 0, 6).Wrap().AlignItems(ui.Center).Children(func() {
			ui.Text(c, fmt.Sprintf("%d 个账号", len(accs))).FontSize(nui.FSXs).TextColor(k.Text3)
			for _, a := range accs {
				l5, _ := win(a, "5h")
				lw, _ := win(a, "week")
				lo := lw
				if l5 >= 0 && (lo < 0 || l5 < lo) {
					lo = l5
				}
				ui.Row(c.Key(a.ID)).Gap(4).Padding(2, 7).Radius(999).Background(k.Well).AlignItems(ui.Center).Tooltip(a.Label + " · " + nui.QuotaLine(a)).Children(func() {
					nui.Dot(c, leftTone(c, lo), 6)
					ui.Text(c, shortAccount(a.Label)).FontSize(nui.FS2xs).TextColor(k.Text2).SingleLine()
				})
			}
		})
	})
}

// ovQuotaTilesCard (C): an account a small tile, two bars.
func ovQuotaTilesCard(c *ui.Context, p *nui.Page, w *client.Workspace) {
	accs := quotaAccounts(w)
	mockCard(c, p, "额度", len(accs), nui.ToneGray, "/quotas", func() {
		k := nui.Tok(c)
		ui.Row(c).Gap(8).Wrap().Padding(2, 2).Children(func() {
			for _, a := range accs[:min(6, len(accs))] {
				l5, _ := win(a, "5h")
				lw, _ := win(a, "week")
				ui.Column(c.Key(a.ID)).Gap(5).Padding(8, 10).Radius(nui.RTile).Background(k.Well.Alpha(.6)).Width(150).Grow(1).MinWidth(140).Children(func() {
					ui.Text(c, shortAccount(a.Label)).FontSize(nui.FSXs).FontWeight(600).TextColor(k.Text).SingleLine()
					tight5 := l5 >= 0 && (lw < 0 || l5 <= lw)
					meter(c, "5h", l5, tight5, 0)
					meter(c, "周", lw, !tight5 && lw >= 0, 0)
				})
			}
		})
		if len(accs) > 6 {
			mockMore(c, p, fmt.Sprintf("还有 %d 个账号", len(accs)-6), "/quotas")
		}
	})
}

// shortAccount: a label made short with meaning: an email's name, a
// plan's provider ("GLM Coding Plan" → "GLM", "MiniMax Token Plan" →
// "MiniMax").
func shortAccount(s string) string {
	if at := strings.Index(s, "@"); at > 0 {
		return s[:at]
	}
	for _, suf := range []string{" Coding Plan", " Token Plan", " TokenHub", " API", " Code"} {
		s = strings.TrimSuffix(s, suf)
	}
	return s
}

// shortModel: "claude-opus-5-5" → "Opus 5.5", "gpt-6.2-sol" → "GPT-6.2 Sol",
// "deepseek-v4-pro" → "DeepSeek V4 Pro".
func shortModel(m string) string {
	m = strings.TrimPrefix(m, "claude-")
	parts := strings.Split(m, "-")
	var out []string
	for i := 0; i < len(parts); i++ {
		s := parts[i]
		if i+1 < len(parts) && isNum(s) && isNum(parts[i+1]) {
			out[len(out)-1] += " " + s + "." + parts[i+1]
			i++
			continue
		}
		switch strings.ToLower(s) {
		case "gpt":
			s = "GPT"
		case "glm":
			s = "GLM"
		case "deepseek":
			s = "DeepSeek"
		default:
			if s != "" && !isNum(s) {
				s = strings.ToUpper(s[:1]) + s[1:]
			}
		}
		if len(out) > 0 && (s == "" || s[0] >= '0' && s[0] <= '9') && strings.HasPrefix(out[len(out)-1], "GPT") {
			out[len(out)-1] += "-" + s
			continue
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

func isNum(s string) bool { _, err := strconv.Atoi(s); return err == nil && s != "" }

// ── Requests ───────────────────────────────────────────────

// ovRoutesCard is where requests went today, as short paths: who asked →
// which model → whose account paid; a bar for how many.
func ovRoutesCard(c *ui.Context, p *nui.Page, w *client.Workspace) {
	type path struct {
		who, model, acc string
		n               int
	}
	var paths []path
	total := 0
	if w.Flow != nil {
		for _, e := range w.Flow.Windows["today"] {
			if e.Refused || e.Requests <= 0 {
				continue
			}
			who := e.Session
			if a, ok := agentByID(w, e.Session); ok {
				who = a.Name
			}
			pa := path{who, shortModel(cmp.Or(e.Upstream, e.Model)), shortAccount(e.Account), e.Requests}
			total += e.Requests
			if i := slices.IndexFunc(paths, func(q path) bool { return q.who == pa.who && q.model == pa.model && q.acc == pa.acc }); i >= 0 {
				paths[i].n += pa.n
				continue
			}
			paths = append(paths, pa)
		}
	}
	slices.SortStableFunc(paths, func(a, b path) int { return b.n - a.n })
	mockCard(c, p, "请求去向", 0, nui.ToneGray, "/routing", func() {
		k := nui.Tok(c)
		if len(paths) == 0 {
			mockEmpty(c, p, "routes", "今天还没有经过额度池的请求。", "", "")
			return
		}
		ui.Text(c, fmt.Sprintf("今天 %d 次请求 · 最多的 %d 条", total, min(5, len(paths)))).FontSize(nui.FSXs).TextColor(k.Text3).Padding(0, 6, 4, 6)
		top := paths[0].n
		for i, pa := range paths[:min(5, len(paths))] {
			ui.Column(c.Key(i)).Gap(3).Padding(5, 6).MinWidth(0).Children(func() {
				ui.Row(c).Gap(5).AlignItems(ui.Center).MinWidth(0).Children(func() {
					ui.Text(c, pa.who).FontSize(nui.FSSm).FontWeight(550).TextColor(k.Text).SingleLine().Shrink(0)
					ui.Text(c, "→").FontSize(nui.FSXs).TextColor(k.Text3)
					ui.Text(c, pa.model).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine().Shrink(0)
					ui.Text(c, "→").FontSize(nui.FSXs).TextColor(k.Text3)
					ui.Text(c, pa.acc).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine().Shrink(1).MinWidth(0)
					ui.Spacer(c)
					ui.Text(c, fmt.Sprint(pa.n)).FontSize(nui.FSXs).TextColor(k.Text3).Shrink(0)
				})
				nui.FillBar(c, float32(pa.n)/float32(top), k.Accent.Alpha(.55), 3)
			})
		}
	})
}

// ── Planned ────────────────────────────────────────────────

func ovPlannedCard(c *ui.Context, p *nui.Page, w *client.Workspace) {
	type plan struct {
		title, route string
		at           time.Time
		rule         bool
	}
	var items []plan
	now := time.Now()
	for _, e := range w.Events {
		at := cmp.Or(e.DeadlineAt, e.PlannedStart)
		if e.Status == "done" || at.IsZero() || at.Before(now.Add(-24*time.Hour)) {
			continue
		}
		items = append(items, plan{e.Title, "/schedule?event=" + e.ID, at, false})
	}
	for _, r := range w.Workflows {
		if r.Disabled || r.Paused || r.NextRun.IsZero() {
			continue
		}
		items = append(items, plan{r.Title, "/rules", r.NextRun, true})
	}
	slices.SortStableFunc(items, func(a, b plan) int { return a.at.Compare(b.at) })
	mockCard(c, p, "计划中的任务", len(items), nui.ToneGray, "/schedule", func() {
		k := nui.Tok(c)
		if len(items) == 0 {
			mockEmpty(c, p, "schedule", "还没有计划。对秘书说“周五前把登录页做完”。", "新建事件", "/schedule?new=1")
			return
		}
		for i, it := range items[:min(4, len(items))] {
			sub := "截止"
			icon := "clock"
			if it.rule {
				sub, icon = "规则 · 下次运行", "loop"
			}
			mockRow(c.Key(i), p, func() { mockIcon(c, icon, k.Text3) }, it.title, sub, it.route, func() {
				ui.Text(c, nui.RunTime(it.at, true)).FontSize(nui.FSXs).TextColor(k.Text2).SingleLine()
			})
		}
	})
}

// ── Direction C's status strip ─────────────────────────────

func ovStrip(c *ui.Context, p *nui.Page, w *client.Workspace, n int) {
	k := nui.Tok(c)
	running := 0
	for _, a := range w.Agents {
		if activeOv(a) {
			running++
		}
	}
	accs := quotaAccounts(w)
	tight, tightLeft := "", 101
	for _, a := range accs {
		for _, kind := range []string{"5h", "week"} {
			if l, _ := win(a, kind); l >= 0 && l < tightLeft {
				tight, tightLeft = shortAccount(a.Label)+map[string]string{"5h": " 5h", "week": " 周"}[kind], l
			}
		}
	}
	reqs := 0
	if w.Flow != nil {
		for _, e := range w.Flow.Windows["today"] {
			reqs += e.Requests
		}
	}
	tile := func(label, value, sub, route string, color ui.Color) {
		t := nui.Frost(c, ui.ButtonBase(c.Key(label)).Column().Radius(nui.RCard)).Padding(10, 14).Gap(2).Grow(1).Width(0).MinWidth(0)
		if n == 1 {
			t.Width(150)
		}
		if t.Hovered() {
			t.Background(k.Hover.Over(k.FrostBG))
		}
		t.Children(func() {
			ui.Text(c, label).FontSize(nui.FSXs).TextColor(k.Text3)
			ui.Text(c, value).FontSize(22).FontWeight(700).TextColor(color).SingleLine()
			ui.Text(c, sub).FontSize(nui.FS2xs).TextColor(k.Text3).SingleLine()
		})
		if t.Clicked() {
			p.Go(route)
		}
	}
	appr, rev, errs := 0, 0, 0
	for _, it := range w.Attention {
		switch it.Kind {
		case client.AttentionApproval:
			appr++
		case client.AttentionReview:
			rev++
		default:
			errs++
		}
	}
	row := ui.Row(c).Gap(12)
	if n == 1 {
		row.Wrap()
	}
	row.Children(func() {
		tile("需要你", fmt.Sprint(len(w.Attention)), fmt.Sprintf("%d 审批 · %d 验收 · %d 出错", appr, rev, errs), "/board?attention=1", k.OrangeFG)
		tile("运行中", fmt.Sprint(running), fmt.Sprintf("%d 个任务", len(activeTasks(w))), "/board", k.Text)
		tile("最紧的额度", fmt.Sprintf("%d%%", tightLeft), tight, "/quotas", leftTone(c, tightLeft))
		tile("今天请求", fmt.Sprint(reqs), "经过额度池", "/routing", k.Text)
	})
}

// leadLabel names a lead once: "主控", or "定价页择优 · 主控".
func leadLabel(name string) string {
	if name == "" || name == "主控" {
		return "主控"
	}
	return name + " · 主控"
}
