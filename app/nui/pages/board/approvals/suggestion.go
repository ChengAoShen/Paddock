package approvals

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// suggestion is the secretary's advice on a card, when it gave one:
// "Secretary suggests: allow — reason", with Take it to answer so.
func suggestion(c *ui.Context, p *nui.Page, ap client.Approval, may bool) {
	s := ap.Suggestion
	if s == nil {
		return
	}
	k := nui.Tok(c)
	verdict, decision := nui.T("allow"), "allow_once"
	if s.Decision == "reject" {
		verdict, decision = nui.T("deny"), "reject_once"
	}
	text := nui.T("Secretary suggests: {0}", verdict)
	if s.Reason != "" {
		text += " — " + s.Reason
	}
	ui.Row(c.Key("suggest")).Gap(8).Padding(6, 8).Radius(nui.RTab).Background(k.AccentSoft).AlignItems(ui.Start).Label(text).Children(func() {
		nui.Icon(c, "person.crop.circle", 13).TextColor(k.AccentInk).MarginTop(1)
		ui.Text(c, text).FontSize(nui.FSSm).TextColor(k.Text).Grow(1).MinWidth(0).MaxLines(3)
		if may {
			if nui.Btn(c, nui.T("Take it"), "", nui.BtnDefault, nui.BtnXs).Tooltip(nui.T("Answer as the secretary suggests")).Clicked() {
				in := client.AnswerInput{ID: ap.ID, Decision: decision}
				if decision == "reject_once" {
					in.Reason = s.Reason
				}
				AnswerWith(p, in)
			}
		}
	})
}
