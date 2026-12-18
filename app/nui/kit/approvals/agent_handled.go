package approvals

import (
	"fmt"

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
	var list []client.Approval
	for _, ap := range w.Routed {
		if !Leaving(a, ap.ID) && (filter == nil || filter(ap)) {
			list = append(list, ap)
		}
	}
	return list
}

// AgentHandled is the area 「Agent 正在处理的审批」: one row each, who
// asks, who handles it, what it asks and where it runs, with Allow and
// Deny for the person to step in. Nothing when no agent handles one.
func AgentHandled(c *ui.Context, p *nui.Page, w *client.Workspace, filter func(client.Approval) bool, phone bool) {
	list := Handled(p.App, w, filter)
	if len(list) == 0 {
		return
	}
	k := nui.Tok(c)
	may := nui.Can(w, "approve")
	ui.Column(c).Gap(8).Label(nui.T("Approvals agents are handling")).Children(func() {
		ui.Row(c).Gap(6).PaddingTop(14).Children(func() {
			ui.Text(c, nui.T("Approvals agents are handling")).FontSize(nui.FSXs).FontWeight(600).TextColor(k.Text3).LetterSpacing(.22)
			nui.Faint(c, fmt.Sprint(len(list)))
		})
		for _, ap := range list {
			handledRow(c.Key(ap.ID), p, w, ap, may, phone)
		}
	})
}

// HandledItem is one request an agent handles, as the area shows it:
// in the asker's conversation, where it waits.
func HandledItem(c *ui.Context, p *nui.Page, w *client.Workspace, ap client.Approval) {
	handledRow(c.Key(ap.ID), p, w, ap, nui.Can(w, "approve"), false)
}

func handledRow(c *ui.Context, p *nui.Page, w *client.Workspace, ap client.Approval, may, phone bool) {
	k := nui.Tok(c)
	asker := nui.AgentName(w, ap.SessionID, ap.Agent)
	handler := nui.AgentName(w, ap.RoutedTo, ap.RoutedToName)
	nui.Card(c).Padding(10, 12).Gap(6).Children(func() {
		ui.Row(c).Gap(6).MinWidth(0).Children(func() {
			nui.Icon(c, "clock", 13).TextColor(k.Text3)
			ui.Text(c, nui.T("{0} is handling it", handler)).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(0)
			nui.Faint(c, "· "+asker).SingleLine().Shrink(1).MinWidth(0)
			ui.Spacer(c)
			nui.Faint(c, nui.Ago(ap.Created)).Shrink(0)
		})
		what := ap.Title
		if ap.Command != "" {
			what = ap.Command
		}
		if ap.Kind == "mode" {
			what = modeAsk(ap)
		}
		ui.Text(c, nui.ShortPaths(what)).FontSize(nui.FSSm).TextColor(k.Text2).Font(nui.Mono).SingleLine().MinWidth(0).Tooltip(what)
		if in := nui.RunsIn(ap.Dir); in != "" {
			nui.Faint(c, in).SingleLine().MinWidth(0).Tooltip(ap.Dir)
		}
		ui.Row(c).Gap(6).MinWidth(0).Children(func() {
			if nui.Btn(c, nui.T("Open {0}", handler), "", nui.BtnGhost, nui.BtnXs).Clicked() {
				nui.OpenAgentID(p.App, ap.RoutedTo, false)
			}
			if nui.Btn(c, nui.T("Open {0}", asker), "", nui.BtnGhost, nui.BtnXs).Clicked() {
				nui.OpenAgentID(p.App, ap.SessionID, false)
			}
			ui.Spacer(c)
			if !may {
				return
			}
			size := nui.BtnXs
			if phone {
				size = btnSize(phone)
			}
			if nui.Btn(c, nui.T("Deny"), "", nui.BtnDefault, size).Tooltip(nui.T("Answer it yourself")).Clicked() {
				AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: "reject_once"})
			}
			if nui.Btn(c, nui.T("Allow"), "", nui.BtnPrimary, size).Tooltip(nui.T("Answer it yourself")).Clicked() {
				AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: "allow_once"})
			}
		})
	})
}
