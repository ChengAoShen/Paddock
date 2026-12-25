package session

import (
	"context"
	"errors"

	"paddock/app/client"
	"paddock/app/nui"
)

// browserItem is "Use the browser" in the conversation's menu: it adds the
// browser's tools to the conversation now, as its agent's first use of the
// browser does; checked once they are added (the header then shows
// "Browser" beside the state).
func (cv *convo) browserItem(m *nui.Menu) {
	on := cv.d().Agent.Browser == client.BrowserOn
	tip := nui.T("Adds the browser's tools to this conversation")
	if on {
		tip = nui.T("Its tools are added")
	}
	m.Item(nui.T("Use the browser")).Checked(on).Icon("globe").Tooltip(tip).Disabled(on).OnClick(func() {
		cv.do(func(ctx context.Context, src client.Source) error {
			b, ok := src.(client.SessionAPI)
			if !ok {
				return errors.New(nui.T("This Hub cannot add the browser to a conversation"))
			}
			return b.AttachBrowser(ctx, cv.id)
		})
	})
}
