package newtask

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/pages/rules"
)

// The Rules step: a review loop's rounds. What starts by itself (a
// schedule, an event, a watch) is an automatic rule: its card opens the
// Rules page's editor, filled in from this form (autoRule).

// numBox is a short number field ("—" when empty: no limit).
func numBox(c *ui.Context, v *string, width float32, label string) ui.Element {
	return nui.TextBox(c, v, "—").Width(width).Label(label)
}

func rulesStep(c *ui.Context, w *client.Workspace, f *form, kind string) {
	k := nui.Tok(c)
	if kind == kReview {
		nui.FieldRow(c, nui.T("Limits"), func() {
			ui.Row(c).Gap(6).Children(func() {
				numBox(c, &f.maxRounds, 64, nui.T("rounds"))
				ui.Text(c, nui.T("rounds")).FontSize(nui.FSSm).TextColor(k.Text)
			})
		})
	}
}

// autoRule opens the rule editor with what the form has so far: its
// prompt as the task, its folder, its team.
func autoRule(p *nui.Page, w *client.Workspace, f *form) {
	r := client.AutoRule{What: client.AutoWhat{Do: client.DoTask, Text: trim(f.prompt)}, Name: trim(f.title),
		Where: client.AutoWhere{Dir: f.path(w), Permission: f.perm}}
	if t := f.team(); isTeam(t) && t != kAdvised && len(f.members) > 0 {
		r.Where.Shape, r.Where.Members = backendKind[t], append([]client.Member(nil), f.members...)
	}
	rules.Edit(r)
	p.App.Go("/rules")
}
