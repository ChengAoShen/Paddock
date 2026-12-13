package plan

import (
	"net/url"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// The old pages' addresses lead here: /schedule to the calendar (its
// ?event= and ?new= kept), /rules to the rules tab. The history entry is
// replaced, not pushed, so Back does not land on the old address and
// come straight back.
func init() {
	nui.Register(nui.PageDef{Head: "schedule", Title: "Plan", View: func(c *ui.Context, p *nui.Page) { p.Replace(Redirect("schedule", p.Query("event"), p.Query("new"))) }})
	nui.Register(nui.PageDef{Head: "rules", Title: "Plan", View: func(c *ui.Context, p *nui.Page) { p.Replace(Redirect("rules", p.Query("event"), p.Query("new"))) }})
}

// Redirect is where an old page's address goes now, with its ?event=
// and ?new= kept.
func Redirect(head, event, isNew string) string {
	out := url.Values{}
	if head == "rules" {
		out.Set("tab", tabRules)
	}
	if event != "" {
		out.Set("event", event)
	}
	if isNew != "" {
		out.Set("new", isNew)
	}
	if len(out) == 0 {
		return "/plan"
	}
	return "/plan?" + out.Encode()
}
