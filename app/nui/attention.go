package nui

import (
	"net/url"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"paddock/app/client"
)

// NeedsYouPath is where a "needs you" badge goes (the sidebar's, the
// rail's, the tray's): the board with its approvals panel open on a
// computer, the board's 需要你 segment on a phone. There is no list page of
// its own: /board?attention=1 was one and now opens the same.
const NeedsYouPath = "/board?panel=approvals"

// OpenNeedsYou goes to NeedsYouPath.
func (a *App) OpenNeedsYou() { a.Go(NeedsYouPath) }

func AttentionLabel(item client.AttentionItem) string {
	switch item.Kind {
	case client.AttentionApproval:
		return T("Approval")
	case client.AttentionBlocked:
		return T("Blocked")
	case client.AttentionDeadlineRisk:
		return T("Deadline risk")
	case client.AttentionMessage:
		return T("New message")
	}
	return T("Needs you")
}

func AttentionPath(item client.AttentionItem) string {
	if item.DeliverableID != "" {
		return "/deliverables/" + url.PathEscape(item.DeliverableID)
	}
	if item.SessionID != "" {
		path := "/session/" + url.PathEscape(item.SessionID)
		if item.ApprovalID != "" {
			path += "?approval=" + url.QueryEscape(item.ApprovalID)
		}
		return path
	}
	return ""
}

func AttentionRow(p *Page, item client.AttentionItem) {
	label := AttentionLabel(item) + " · " + item.Title
	path := AttentionPath(item)
	button := ui.ButtonBase().Key(item.ID).Style(s.MinWidth(0), s.Width(s.Fill), s.MinHeight(32), s.Padding(5, 8), s.Justify(s.Start), s.Radius(RTile), s.Background(Tok().OrangeBG)).
		Label(label).Tooltip(item.Detail).Disabled(path == "")
	button.Children(func() {
		ui.Text(label).Style(s.FontSize(FSXs), s.TextColor(Tok().OrangeFG), s.MaxLines(2))
	})
	button.OnClick(func() {
		p.Go(path)
	})
}
