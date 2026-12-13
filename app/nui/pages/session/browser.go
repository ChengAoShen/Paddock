package session

import (
	"context"
	"errors"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// browserItem is "Use the browser" in the conversation's menu: it adds
// the browser's tools to the conversation now, as its agent's first use
// of the browser does; checked once they are added (the header then shows
// "Browser" beside the state).
func browserItem(m *ui.Menu, p *nui.Page, a client.Agent) {
	on := a.Browser == client.BrowserOn
	label := nui.T("Use the browser")
	tip := nui.T("Adds the browser's tools to this conversation")
	if on {
		tip = nui.T("Its tools are added")
	}
	it := nui.MenuLine(m.Item(label).Checked(on), "globe", label, "").Tooltip(tip).Disabled(on)
	if !it.Chosen() || on {
		return
	}
	id := a.ID
	p.App.Do(func(ctx context.Context, s client.Source) error {
		b, ok := s.(client.SessionAPI)
		if !ok {
			return errors.New(nui.T("This Hub cannot add the browser to a conversation"))
		}
		return b.AttachBrowser(ctx, id)
	}, func() { p.App.Reload("session:" + id) })
}
