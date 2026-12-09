package newtask

import (
	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/pages/rules"
)

// What starts by itself (a schedule, an event, a watch) is an automatic
// rule: its card opens the Rules page's editor, filled in from this form
// (autoRule).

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
