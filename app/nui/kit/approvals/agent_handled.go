package approvals

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// A teammate's request goes to the agent that delegated its work, not to
// the person (the Hub's one queue, client.Workspace.Routed). They do not
// count as waiting for the person; they show apart, under the queue, so
// the person sees who handles what and can step in: answer it here, or
// open either conversation.

// Handled are the requests agents handle now, without those being
// answered.
func Handled(a *nui.App, w *client.Workspace, filter func(client.Approval) bool) []client.Approval {
	if w == nil {
		return nil
	}
	return staying(a, w.Routed, filter)
}

// AgentHandled is the area 「Agent 正在处理的审批」: one row each, who
// asks, who handles it, what it asks and where it runs, with Allow and
// Deny for the person to step in. Nothing when no agent handles one.
func AgentHandled(p *nui.Page, filter func(client.Approval) bool, phone bool) {
	list := nui.PickList(p, func(w *client.Workspace) []client.Approval { return Handled(p.App, w, filter) })
	ui.Show(func() bool { return len(list.Get()) > 0 }, func() {
		ui.Column().Style(s.Gap(8)).Label(nui.T("Approvals agents are handling")).Children(func() {
			ui.Row().Style(s.Gap(6), s.Padding(14, 0, 0, 0)).Children(func() {
				nui.Faint(nui.T("Approvals agents are handling")).Style(s.FontWeight(600), s.LetterSpacing(.22))
				nui.Count(func() int { return len(list.Get()) })
			})
			ui.For(list, func(ap client.Approval) string { return ap.ID }, func(ap client.Approval) { HandledItem(p, ap, phone) })
		})
	})
}

// HandledItem is one request an agent handles, as the area shows it, and
// the asker's conversation, where it waits.
func HandledItem(p *nui.Page, ap client.Approval, phone bool) {
	can := may(p)
	name := func(id, or string) *ui.Memo[string] {
		return nui.Pick(p, func(w *client.Workspace) string { return nui.AgentName(w, id, or) })
	}
	k := nui.Tok()
	asker, handler := name(ap.SessionID, ap.Agent), name(ap.RoutedTo, ap.RoutedToName)
	say := func(text string, who *ui.Memo[string]) func() string {
		return func() string { return nui.T(text, who.Get()) }
	}
	nui.Card().Style(s.Padding(10, 12), s.Gap(6)).Children(func() {
		ui.Row().Style(s.Gap(6), s.MinWidth(0)).Children(func() {
			nui.Icon("clock", 13).Style(s.TextColor(k.Text3))
			ui.Text(say("{0} is handling it", handler)).Style(s.FontSize(nui.FSSm), s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true), s.NoShrink(true))
			nui.Faint(func() string { return "· " + asker.Get() }).Style(s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
			ui.Spacer()
			nui.Faint(nui.Ago(ap.Created)).Style(s.NoShrink(true))
		})
		what := ap.Title
		if ap.Command != "" {
			what = ap.Command
		}
		if ap.Kind == "mode" {
			what = modeAsk(ap)
		}
		ui.Text(nui.ShortPaths(what)).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2), s.Font(nui.Mono), s.SingleLine(true), s.MinWidth(0)).Tooltip(what)
		if in := nui.RunsIn(ap.Dir); in != "" {
			nui.Faint(in).Style(s.SingleLine(true), s.MinWidth(0)).Tooltip(ap.Dir)
		}
		ui.Row().Style(s.Gap(6), s.MinWidth(0)).Children(func() {
			nui.Btn(say("Open {0}", handler), "", nui.BtnGhost, nui.BtnXs).OnClick(func() {
				nui.OpenAgentID(p.App, ap.RoutedTo, false)
			})
			nui.Btn(say("Open {0}", asker), "", nui.BtnGhost, nui.BtnXs).OnClick(func() {
				nui.OpenAgentID(p.App, ap.SessionID, false)
			})
			ui.Spacer()
			size := nui.BtnXs
			if phone {
				size = nui.BtnMd
			}
			ui.Show(can, func() {
				nui.Btn(nui.T("Deny"), "", nui.BtnDefault, size).Tooltip(nui.T("Answer it yourself")).OnClick(func() {
					AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: "reject_once"})
				})
				nui.Btn(nui.T("Allow"), "", nui.BtnPrimary, size).Tooltip(nui.T("Answer it yourself")).OnClick(func() {
					AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: "allow_once"})
				})
			})
		})
	})
}
