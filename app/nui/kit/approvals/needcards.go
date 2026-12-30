package approvals

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// What needs the person on a phone, each a card that says enough to decide
// on: who asks what, what it was asked to do and how far it is (the Hub's
// recap, internal/team/recap.go), and the answers most given. A dangerous
// operation is only denied here; the rest of what an item takes is on its
// sheet (Needs), which a tap on its words opens.

// Cards draws the items.
func (n *Needs) Cards() {
	// The cards move up as one is answered: a second tap meant for it must
	// not answer the one now under the finger.
	c := ui.Current()
	var moved time.Time
	ui.Watch(func() int { return len(n.list.Get()) }, func(_, was int) {
		if was > 0 {
			moved = c.Now()
		}
	})
	still := func(do func()) func() {
		return func() {
			if moved.IsZero() || c.Now().Sub(moved) >= settle {
				do()
			}
		}
	}
	ui.Column().Style(s.Gap(10)).Children(func() {
		ui.For(func() []string {
			var ids []string
			for _, it := range n.list.Get() {
				ids = append(ids, it.ID)
			}
			return ids
		}, func(id string) string { return id }, func(id string) { n.card(id, still) })
	})
}

// needView is what a card shows of its item.
type needView struct {
	it       client.AttentionItem
	who      asker
	doing    string
	ask, cmd string
	files    string
	kind     string // needPlain, needSheet, needReply or needAnswering
	danger   bool
}

const (
	needPlain = "plain" // allowed or denied with one tap
	needSheet = "sheet" // answered on its sheet
	needReply = "reply" // answered with words, or where it is
)

func (n *Needs) viewOf(w *client.Workspace, id string) needView {
	i := slices.IndexFunc(n.list.Get(), func(it client.AttentionItem) bool { return it.ID == id })
	if w == nil || i < 0 {
		return needView{}
	}
	it := n.list.Get()[i]
	v := needView{it: it, who: askerOf(w, it.SessionID, "", it.Agent), doing: it.Doing, danger: it.HighRisk, kind: needReply}
	if it.ProjectName != "" {
		v.who.line, _, _ = strings.Cut(v.who.line, " · ")
		v.who.line += " · " + it.ProjectName
	}
	if j := slices.IndexFunc(w.Agents, func(a client.Agent) bool { return a.ID == it.SessionID }); v.doing == "" && j >= 0 && w.Agents[j].Role != client.RoleLead {
		v.doing = strings.TrimSpace(w.Agents[j].TaskDesc)
	}
	if it.Kind != client.AttentionApproval {
		v.ask = cmp.Or(it.Ask, NeedText(it))
		if it.SubKind == "error" {
			v.ask = nui.T("Stopped: {0}", v.ask)
		}
		return v
	}
	v.ask, v.kind = NeedText(it), needSheet
	for _, ap := range w.Approvals {
		if ap.ID != it.ApprovalID || ap.ID == "" {
			continue
		}
		v.cmd = ap.Command
		if v.cmd == v.ask {
			v.ask = nui.T("Wants to run a command")
			if ap.ReadOnly {
				v.ask = nui.T("Wants to read")
			}
		}
		if v.cmd == "" {
			var names []string
			for _, f := range ap.Files {
				names = append(names, f.Path)
			}
			if v.files = strings.Join(names, ", "); strings.Contains(v.ask, v.files) {
				v.files = "" // the title says it
			}
		}
		switch ap.Kind {
		case "question", "workflow_limit", "confirm", "continue", "mode":
		default:
			if !ap.Danger && !it.HighRisk {
				v.kind = needPlain
			}
		}
		v.danger = v.danger || ap.Danger
		if Leaving(n.p.App, ap.ID) {
			v.kind = needAnswering
		}
	}
	return v
}

func (n *Needs) card(id string, still func(func()) func()) {
	p, k := n.p, nui.Tok()
	at := nui.Pick(p, func(w *client.Workspace) needView { return n.viewOf(w, id) })
	can := may(p)
	full := nui.Pick(p, func(w *client.Workspace) bool { return nui.Can(w, "full") })
	ui.DynamicOn(at.Get, func(v needView) {
		if v.it.ID == "" {
			return
		}
		it := v.it
		sheet := still(func() { n.Open(id) })
		talk := still(func() { n.goTo(it, func() {}) })
		more := sheet
		if v.kind == needReply {
			more = talk
		}
		nui.Card().Style(s.Padding(12, 14), s.Gap(8)).Children(func() {
			ui.ButtonBase().Style(s.Direction(s.Vertical), s.Gap(8), s.Align(s.Stretch), s.Justify(s.Start), s.Width(s.Fill), s.MinWidth(0)).Label(v.ask).OnClick(more).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.MinWidth(0)).Children(func() {
					v.who.markOf(20)
					kit.PhoneLine(v.who.line).Style(s.Grow(1))
					if v.danger {
						nui.Pill(nui.T("Dangerous"), nui.ToneError).Style(s.NoShrink(true))
					}
					if !it.Created.IsZero() {
						kit.PhoneText(p.Ago(it.Created), kit.PhoneSub, k.Text3).Style(s.NoShrink(true))
					}
				})
				ui.Text(v.ask).Style(s.FontSize(16), s.FontWeight(600), s.TextColor(k.Text), s.MaxLines(3), s.MinWidth(0))
				if text := cmp.Or(v.cmd, v.files); text != "" {
					kit.Well(ui.Column().Style(s.Padding(7, 10)), 10).Children(func() {
						ui.Text(text).Style(s.Font(nui.Mono), s.FontSize(kit.PhoneSub), s.TextColor(k.Text), s.MaxLines(3))
					})
				}
				recapLines(v.doing, it.Progress)
			})
			btn := func(label string, kind nui.BtnKind, do func()) { kit.PhoneBtn(label, kind).OnClick(do) }
			answer := func(decision string) func() {
				return still(func() { AnswerWith(p, client.AnswerInput{ID: it.ApprovalID, Decision: decision}) })
			}
			row := func(btns func()) { ui.Row().Style(s.Gap(10)).Children(btns) }
			switch v.kind {
			case needAnswering:
				row(func() { kit.PhoneLine(nui.T("Answering…")) })
			case needPlain:
				ui.Show(can, func() {
					row(func() {
						btn(nui.T("Deny"), nui.BtnDefault, answer("reject_once"))
						btn(nui.T("Allow once"), nui.BtnPrimary, answer("allow_once"))
					})
				})
			case needSheet:
				row(func() {
					if v.danger && it.SubKind != "workflow_limit" {
						ui.Show(can, func() { btn(nui.T("Deny"), nui.BtnDefault, answer("reject_once")) })
						btn(nui.T("See details"), nui.BtnDefault, sheet)
						return
					}
					label := nui.T("See details")
					if it.SubKind == "question" {
						label = nui.T("Answer")
					}
					btn(label, nui.BtnPrimary, sheet)
				})
			case needReply:
				row(func() {
					label := nui.T("Open conversation")
					if it.SessionID == "" {
						label = nui.T("Open the plan")
					}
					btn(label, nui.BtnDefault, talk)
					if it.SessionID != "" {
						ui.Show(full, func() { btn(nui.T("Reply"), nui.BtnPrimary, still(func() { n.reply(it) })) })
					}
				})
			}
		})
	})
}

// recapLines are what the agent was asked to do and how far it is; a line
// nobody knows is not there.
func recapLines(doing, progress string) {
	if doing == "" && progress == "" {
		return
	}
	k := nui.Tok()
	line := func(label, text string) {
		if text == "" {
			return
		}
		ui.Row().Style(s.Gap(10), s.Align(s.Start), s.MinWidth(0)).Children(func() {
			ui.Text(label).Style(s.FontSize(kit.PhoneSub), s.TextColor(k.Text3), s.MinWidth(28), s.NoShrink(true))
			ui.Text(text).Style(s.FontSize(kit.PhoneSub), s.TextColor(k.Text2), s.MaxLines(2), s.Grow(1), s.Basis(0), s.MinWidth(0))
		})
	}
	ui.Column().Style(s.Gap(3), s.MinWidth(0)).Children(func() {
		line(nui.T("Task"), doing)
		line(nui.T("So far"), progress)
	})
}

// reply opens a sheet for a message to the item's agent.
func (n *Needs) reply(it client.AttentionItem) {
	n.p.OpenDialog(func(open *ui.Signal[bool]) {
		text := ui.NewSignal("")
		words := func() string { return strings.TrimSpace(text.Get()) }
		kit.Sheet(open, nui.T("Reply"), func(done func()) {
			ui.Column().Style(s.Gap(12)).Children(func() {
				ui.Text(cmp.Or(it.Ask, NeedText(it))).Style(s.FontSize(kit.PhoneTitle), s.TextColor(nui.Tok().Text2))
				nui.TextAreaBox(text, nui.T("Your answer, or what to do instead")).Lines(3, 8).AutoFocus()
				ui.Row().Style(s.Gap(10)).Children(func() {
					kit.PhoneBtn(nui.T("Cancel"), nui.BtnDefault).OnClick(done)
					kit.PhoneBtn(nui.T("Send"), nui.BtnPrimary).Disabled(func() bool { return words() == "" }).OnClick(func() {
						in := client.PromptInput{Text: strings.TrimSpace(text.Peek())}
						done()
						n.p.App.Do(func(ctx context.Context, src client.Source) error { return src.Prompt(ctx, it.SessionID, in) }, func() {
							n.p.App.SeeSession(it.SessionID)
							n.p.App.Toast(nui.T("Sent"))
						})
					})
				})
			})
		}, nil, nui.Busy(func() bool { return words() != "" }))
	})
}
