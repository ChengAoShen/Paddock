package graph

import (
	"github.com/egoist/mygo/ui"
	"math"
	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"strconv"
	"strings"
	"time"
)

// ── Small pieces ──

// statusColor is a status word's dot color ("waiting", "running"…).
func statusColor(k *nui.Tokens, st string) ui.Color {
	switch st {
	case "running", "starting":
		return k.Green
	case "waiting":
		return k.Orange
	case "error":
		return k.Red
	}
	return k.Gray
}

// groupMark is a team's mark: the most urgent among its agents.
func (g *gview) groupMark(gr *Group) nui.StateKind {
	m := nui.MarkOfStatus(client.Status(gr.Status))
	for _, a := range gr.Agents {
		m = max(m, g.p.App.MarkOf(*a))
	}
	return m
}

// pill is a card's pill: one size from the small text, 1.8em high.
func pill(c *ui.Context, text string, tone nui.Tone, fs float32) ui.Element {
	k := nui.Tok(c)
	fg, bg := k.GrayFG, k.GrayBG
	switch tone {
	case nui.ToneOK:
		fg, bg = k.GreenFG, k.GreenBG
	case nui.ToneWarn:
		fg, bg = k.OrangeFG, k.OrangeBG
	case nui.ToneError:
		fg, bg = k.RedFG, k.RedBG
	case nui.ToneAccent:
		fg, bg = k.BlueFG, k.BlueBG
	case nui.ToneGold:
		fg, bg = k.GoldFG, k.Gold.Alpha(.2)
	}
	return kit.Fill(ui.Row(c).Height(fs*1.8).Padding(0, fs*.65), bg, 999).Shrink(0).AlignItems(ui.Center).Children(func() {
		ui.Text(c, text).FontSize(fs).FontWeight(600).TextColor(fg).SingleLine()
	})
}

// pillH is the height of a card's pill: 1.8em, down to 1.45em while the
// cards are tight (zoomed out towards the smallest size that shows their
// three lines: layer), so that the lines still fit the card.
func (g *gview) pillH(fs float32) float32 {
	if g.tight {
		return fs * (1.45 + .35*g.tightOf())
	}
	return fs * 1.8
}

// tightOf is how far the zoom is from midBelow (0) to tightBelow (1).
func (g *gview) tightOf() float32 {
	return min(1, max(0, (g.kq-midBelow)/(tightBelow-midBelow)))
}

// pill is a card's pill at the card's pill height.
func (g *gview) pill(text string, tone nui.Tone, fs float32) ui.Element {
	return pill(g.c, text, tone, fs).Height(g.pillH(fs))
}

// statePill is an agent's state (board.tsx StatePill).
func (g *gview) statePill(a *client.Agent, fs float32) {
	switch {
	case a.Offline:
		g.pill(nui.T("Offline"), nui.ToneWarn, fs)
		return
	case a.Shown() == client.StatusWaiting:
		g.pill(nui.T("Waiting for approval"), nui.ToneWarn, fs)
		return
	case a.Role == client.RoleLead && a.Status == client.StatusRunning:
		for _, x := range g.w.Agents {
			if x.TaskID == a.TaskID && x.Role != client.RoleLead && x.Role != client.RoleSubagent && x.Status == client.StatusRunning {
				g.pill(nui.T("Coordinating"), nui.ToneAccent, fs)
				return
			}
		}
	case a.Asleep:
		g.pill(nui.AsleepText(*a), nui.ToneGray, fs) // as the sidebar and the conversation's head say, not "Stopped"
		return
	}
	tone := nui.ToneGray
	switch a.Status {
	case client.StatusRunning, client.StatusStarting:
		tone = nui.ToneOK
	case client.StatusError:
		tone = nui.ToneError
	}
	if a.Background {
		g.pill(nui.T("Running in the background"), nui.ToneOK, fs)
		return
	}
	g.pill(stateWord(string(a.Status)), tone, fs)
}

func (g *gview) statusTag(a *client.Agent, fs float32) {
	if a.Planned {
		g.pill(nui.T("Planned"), nui.ToneGray, fs)
		return
	}
	if a.Draft {
		g.pill(nui.T("Draft"), nui.ToneGray, fs)
		return
	}
	if !g.machines.of(a).online {
		g.pill(nui.T("Offline"), nui.ToneGray, fs)
		return
	}
	if n := g.approvals[a.ID]; n > 0 {
		if g.lod != LodFar && len(client.AttentionForSession(g.w, a.ID)) > 0 {
			// The orange bubble over the card says it (bubble): not its
			// count again in here (需要你处理 · 3 over a 3).
			return
		}
		words := nui.T("Awaiting approval · {0}", n)
		if g.tight {
			// The count alone (the card's orange ring says what it
			// counts): the name keeps its room on a small card.
			g.pill(itoa(n), nui.ToneWarn, fs).Tooltip(words).Label(words)
			return
		}
		g.pill(words, nui.ToneWarn, fs)
		return
	}
	g.statePill(a, fs)
}

// bypass is the gold bypass mark, with a one-click revoke.
func (g *gview) bypass(a *client.Agent, fs float32) {
	c, k := g.c, g.k
	tip := nui.T("Bypass: everything runs without asking")
	if !a.ModeUntil.IsZero() {
		if left := int(math.Round(time.Until(a.ModeUntil).Minutes())); left > 0 {
			tip = nui.T("Bypass for {0} more min: everything runs without asking", left)
		}
	}
	kit.Fill(ui.Row(c).Height(g.pillH(fs)).Padding(0, fs*.65).Gap(3), k.Gold.Alpha(.2), 999).
		InsetShadow(0, 0, 0, 1, k.Gold.Alpha(.45)).Shrink(0).AlignItems(ui.Center).Tooltip(tip).Children(func() {
		ui.Text(c, nui.Bypass()).FontSize(fs).FontWeight(600).TextColor(k.GoldFG).SingleLine()
		if g.canFull {
			x := ui.ButtonBase(c).Size(fs, fs).Center().TextColor(k.GoldFG).Label(nui.T("Revoke bypass")).Tooltip(nui.T("Revoke bypass"))
			if x.Hovered() {
				x.TextColor(k.RedFG)
			}
			x.Children(func() { nui.Icon(c, "xmark", fs*.8) })
			if x.Clicked() {
				g.act("revoke", a.ID)
			}
		}
	})
}

// markOf is a card's state mark; st is its status word (layer).
func (g *gview) markOf(a *client.Agent, st string, off bool) nui.StateKind {
	if off {
		return nui.MarkNone
	}
	if a.Asleep && st == string(client.StatusStopped) {
		st = string(client.StatusIdle)
	}
	m := nui.MarkOfStatus(client.Status(st))
	if g.p.App.Unread(a.ID) {
		m = max(m, nui.MarkUnread)
	}
	return m
}

// markDot is the vendor's mark with its state's mark at the corner.
func (g *gview) markDot(a *client.Agent, size float32, st string, off bool) {
	c, k := g.c, g.k
	ui.Box(c).Size(size, size).Shrink(0).Children(func() {
		nui.Mark(c, a.Icon, a.ProgramName, size)
		m := g.markOf(a, st, off)
		if m == nui.MarkNone {
			return
		}
		d, rim := size*.34, 2/g.kq
		kit.Fill(ui.Box(c).Absolute().Right(-size*.14).Bottom(-size*.14).Size(d+2*rim, d+2*rim), k.SegOn, d/2+rim).Center().
			Children(func() { nui.StateMark(c, m, d) })
	})
}

func (g *gview) counts(gr *Group, fs float32) {
	c, k := g.c, g.k
	var run, wait, errs int
	for _, a := range working(gr.Agents) {
		switch {
		case a.Shown() == client.StatusWaiting:
			wait++
		case a.Status == client.StatusError:
			errs++
		case a.Status == client.StatusRunning || a.Status == client.StatusStarting:
			run++
		}
	}
	if run+wait+errs == 0 {
		return
	}
	ui.Row(c).Gap(fs * .6).Shrink(0).AlignItems(ui.Center).Children(func() {
		for _, x := range []struct {
			n   int
			col ui.Color
			tip string
		}{{run, k.Green, "Running"}, {wait, k.Orange, "Waiting for approval"}, {errs, k.Red, "Error"}} {
			if x.n == 0 {
				continue
			}
			ui.Row(c).Gap(fs * .3).AlignItems(ui.Center).Tooltip(nui.T(x.tip)).Children(func() {
				nui.Dot(c, x.col, fs*.6)
				ui.Text(c, itoa(x.n)).FontSize(fs).TextColor(k.Text2).FontFeatures("tnum")
			})
		}
	})
}

func itoa(n int) string { return strconv.Itoa(n) }

// name is an agent's name, or the field renaming it.
func (g *gview) name(a *client.Agent, sub bool, fs float32, grow bool) {
	c, k, s := g.c, g.k, g.s
	if s.renaming == a.ID {
		in := kit.Fill(ui.TextInput(c, &s.renameText).AutoFocus().FontSize(fs).FontWeight(600).Grow(1).MinWidth(0).Height(fs*1.6).
			Padding(0, 6), k.FieldBG, 6).Border(1, k.Accent).Shadow(0, 0, 0, 3, k.AccentSoft).MaxLength(40).Label(nui.T("Rename"))
		if in.Submitted() {
			g.rename(a.ID, s.renameText)
		} else if in.Shortcut(0, ui.KeyEscape) {
			s.renaming = ""
		} else if in.FocusLeft() {
			g.rename(a.ID, s.renameText)
		}
		return
	}
	name := CardName(*a)
	if sub {
		name = clipName(a.Name)
	} else if gr := g.s.L.GroupByKey["t:"+a.TaskID]; gr != nil && gr.Solo && gr.Title != "" && a.Role != client.RoleAdvisor {
		// The card is the tree: it carries the task's title, not "Lead".
		name = gr.Title
	}
	t := ui.Text(c, name).FontSize(fs).FontWeight(600).TextColor(k.Text).SingleLine().MinWidth(0).Shrink(1)
	if grow {
		t.Grow(1)
	}
}

// summary is a folded tree: status, agents, pending approvals, cost.
func (g *gview) summary(n *Node, isHit bool) {
	c, k := g.c, g.k
	gr := g.s.L.GroupByKey[n.Sum]
	if gr == nil {
		return
	}
	b := kit.Frost(c, ui.ButtonBase(c).Fill(), nui.RStrip).
		InsetShadow(0, 1, 0, 0, k.GlassHighlight).Column().AlignItems(ui.Stretch).Justify(ui.Start).Tooltip(nui.T("Expand the tree"))
	if b.Hovered() {
		b.Shadow(0, 8, 32, 0, k.GlassShadow).Shadow(0, 0, 0, 3, k.AccentGlow)
	} else {
		b.Shadow(0, 2, 12, 0, k.AccentGlow)
	}
	if gr.Status == "waiting" || isHit {
		col := k.Orange
		if isHit {
			col = k.Accent
		}
		b.DrawOver(func(p *ui.Painter, r ui.Rect) { ring(p, r, 3, nui.RStrip+3, 2, col) })
	}
	var recent time.Time
	for _, a := range gr.Agents {
		if a.Updated.After(recent) {
			recent = a.Updated
		}
	}
	tName, tSm, tXs := g.fz(11, 14, 17), g.fz(11, 12, 14), g.fz(11, 11, 13)
	px, py := min(14, 14/g.kq), min(12, 12/g.kq)
	gap := float32(6)
	b.Children(func() {
		g.tight = g.lod == LodNormal && g.kq < tightBelow // as a card's (layer)
		defer func() { g.tight = false }()
		if g.tight {
			t := g.tightOf()
			py, gap = 7+5*t, 2+4*t
		}
		if g.lod <= LodMid {
			pad := float32(6)
			if g.lod == LodMid {
				pad = px
			}
			ui.Row(c).Fill().Padding(py, pad).Gap(tName * .55).AlignItems(ui.Center).Opacity(g.lodIn).Children(func() {
				nui.StateMark(c, g.groupMark(gr), tName*.55)
				ui.Text(c, gr.Title).FontSize(tName).FontWeight(600).TextColor(k.Text).SingleLine().MinWidth(0).Shrink(1).Grow(1)
				if g.lod == LodMid {
					g.counts(gr, tSm)
				}
			})
			return
		}
		ui.Column(c).Fill().Padding(py, px).Gap(gap).Opacity(g.lodIn).Children(func() {
			ui.Row(c).Gap(tName * .55).AlignItems(ui.Center).MinWidth(0).Children(func() {
				nui.StateMark(c, g.groupMark(gr), tName*.55)
				ui.Text(c, gr.Title).FontSize(tName).FontWeight(600).TextColor(k.Text).SingleLine().MinWidth(0).Grow(1).Shrink(1)
				g.wfBadge(gr.TaskID, tSm)
			})
			ui.Row(c).Children(func() {
				if gr.Approvals > 0 {
					g.pill(nui.T("Awaiting approval · {0}", gr.Approvals), nui.ToneWarn, tSm)
				} else {
					tone := nui.ToneGray
					switch gr.Status {
					case "running":
						tone = nui.ToneOK
					case "waiting":
						tone = nui.ToneWarn
					case "error":
						tone = nui.ToneError
					}
					g.pill(stateWord(gr.Status), tone, tSm)
				}
			})
			parts := []string{nui.AgentsText(started(gr.Agents)), money(gr.Cost)}
			if t := nui.AgoText(recent); t != "" {
				parts = append(parts, t)
			}
			ui.Text(c, strings.Join(parts, " · ")).FontSize(tXs).TextColor(k.Text3).SingleLine()
		})
	})
	if b.Clicked() {
		setFold(g.p.App, "g:"+baseKey(gr.Key), true)
	}
}

// wfBadge marks a tree run by a workflow (its kind's icon).
func (g *gview) wfBadge(taskID string, fs float32) {
	if taskID == "" {
		return
	}
	for _, t := range g.w.Tasks {
		if t.ID == taskID && len(t.Badges) > 0 {
			k := g.k
			kit.Well(g.c, ui.Row(g.c).Gap(3).Height(g.pillH(fs)).Padding(0, fs*.5), 999).AlignItems(ui.Center).Shrink(0).Children(func() {
				for _, b := range t.Badges {
					nui.Icon(g.c, badgeIcon(b), fs).TextColor(k.Text2)
				}
			})
			return
		}
	}
}

func badgeIcon(b string) string {
	switch b {
	case "loop":
		return "loop"
	case "trigger":
		return "bolt"
	case "watch":
		return "eye"
	}
	return "schedule"
}

var regionIcons = map[GroupBy]string{ByProject: "folder", ByDevice: "cpu", ByVendor: "sparkle", ByStatus: "list.bullet"}

func regionIcon(a *nui.App) string {
	if i, ok := regionIcons[CurrentPrefs(a).GroupBy]; ok {
		return i
	}
	return "folder"
}

// strip is a folded region: one title strip.
func (g *gview) strip(n *Node) {
	c, k := g.c, g.k
	gr := g.s.L.GroupByKey[n.Sum]
	if gr == nil {
		return
	}
	fs := g.fz(11, nui.FS, 17)
	b := nui.Glass(c, ui.ButtonBase(c).Fill().Padding(0, 16).Gap(8).Radius(nui.RStrip).Justify(ui.Start).AlignItems(ui.Center)).
		Tooltip(nui.T("Expand the region"))
	if b.Hovered() {
		b.Shadow(0, 0, 0, 3, k.AccentGlow)
	}
	b.Children(func() {
		nui.Icon(c, "chevron.right", fs*.9).TextColor(k.Text3)
		nui.Icon(c, regionIcon(g.p.App), fs*1.05).TextColor(k.Text3)
		ui.Text(c, gr.Title).FontSize(fs).FontWeight(600).TextColor(k.Text).SingleLine().MinWidth(0).Shrink(1)
		ui.Text(c, nui.AgentsText(started(gr.Agents))).FontSize(fs).TextColor(k.Text3).SingleLine().Shrink(0)
		g.counts(gr, fs*.92)
		ui.Box(c).Grow(1)
		if gr.Cost > 0 {
			ui.Text(c, money(gr.Cost)).FontSize(fs).TextColor(k.Text3).FontFeatures("tnum").Shrink(0)
		}
	})
	if b.Clicked() {
		setFold(g.p.App, "g:"+gr.Key, true)
	}
}

// wfCard is a schedule or trigger with no run now.
func (g *gview) wfCard(n *Node) {
	c, k := g.c, g.k
	var f *client.WorkflowInfo
	for i := range g.w.Workflows {
		if g.w.Workflows[i].ID == n.Wf {
			f = &g.w.Workflows[i]
		}
	}
	if f == nil {
		return
	}
	tName, tSm := g.fz(11, 14, 17), g.fz(11, 12, 14)
	tLogo := min(80, g.fz(14, 24, 24))
	card := kit.Fill(ui.Column(c).Fill(), k.FrostBG, nui.RStrip).Border(1, k.Dash).BorderStyle(ui.BorderDashed).
		InsetShadow(0, 1, 0, 0, k.GlassHighlight).Tooltip(f.Title)
	icon := "schedule"
	if len(f.Badges) > 0 {
		icon = badgeIcon(f.Badges[0])
	}
	card.Children(func() {
		if g.lod == LodFar {
			ui.Box(c).Fill().Center().Children(func() { nui.Icon(c, icon, tLogo).TextColor(k.Text3) })
			return
		}
		ui.Column(c).Fill().Padding(min(12, 12/g.kq), min(14, 14/g.kq)).Gap(8).Justify(ui.Center).Children(func() {
			ui.Row(c).Gap(tName * .55).AlignItems(ui.Center).MinWidth(0).Children(func() {
				nui.Icon(c, icon, tName*1.15).TextColor(k.Text3)
				ui.Text(c, f.Title).FontSize(tName).FontWeight(600).TextColor(k.Text).SingleLine().MinWidth(0).Shrink(1)
			})
			if g.lod >= LodNormal {
				var parts []string
				if f.Cron != "" {
					parts = append(parts, f.Cron)
				}
				if f.Paused {
					parts = append(parts, nui.T("Paused"))
				}
				if len(parts) > 0 {
					ui.Text(c, strings.Join(parts, " · ")).FontSize(tSm).TextColor(k.Text2).SingleLine()
				}
			}
		})
	})
}
