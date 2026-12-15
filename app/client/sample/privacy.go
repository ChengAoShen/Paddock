package sample

import (
	"context"

	"paddock/app/client"
)

// SetMask turns the sample's masking on or off.
func (m *Mock) SetMask(ctx context.Context, on bool) error {
	m.mu.Lock()
	m.st.ws.Mask = &on
	m.notify(client.Change{Kind: "workspace"})
	m.mu.Unlock()
	return nil
}
