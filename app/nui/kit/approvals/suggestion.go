package approvals

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// suggestion is the secretary's advice on a card, when it gave one:
// "Secretary suggests: allow — reason", with Take it to answer so.
func suggestion(p *nui.Page, ap client.Approval, can *ui.Memo[bool], how look) {
	s := ap.Suggestion
	if s == nil {
		return
	}
	k := nui.Tok()
	verdict, decision := nui.T("allow"), "allow_once"
	if s.Decision == "reject" {
		verdict, decision = nui.T("deny"), "reject_once"
	}
	text := nui.T("Secretary Bot suggests: {0}", verdict)
	if s.Reason != "" {
		text += " — " + s.Reason
	}
	take := func() {
		in := client.AnswerInput{ID: ap.ID, Decision: decision}
		if decision == "reject_once" {
			in.Reason = s.Reason
		}
		AnswerWith(p, in)
	}
	if how.phone {
		ui.Row().Style(style.Gap(8), style.Align(style.Start)).Label(text).Children(func() {
			nui.SecretaryAvatar(20)
			ui.Text(text).Style(style.FontSize(kit.PhoneSub), style.TextColor(k.Text2), style.LineHeight(1.45), style.Grow(1), style.Basis(0), style.MinWidth(0))
		})
		return // Deny and Allow once are right under it: no third button that is one of them
	}
	ui.Row().Style(style.Gap(8), style.Padding(6, 8), style.Radius(nui.RTab), style.Background(k.AccentSoft), style.Align(style.Start)).Label(text).Children(func() {
		nui.SecretaryAvatar(18)
		ui.Text(text).Style(style.FontSize(nui.FSSm), style.TextColor(k.Text), style.Grow(1), style.MinWidth(0), style.MaxLines(3))
		ui.Show(can, func() {
			nui.Btn(nui.T("Take it"), "", nui.BtnDefault, nui.BtnXs).Tooltip(nui.T("Answer as Secretary Bot suggests")).OnClick(take)
		})
	})
}
