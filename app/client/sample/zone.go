package sample

import (
	"context"
	"fmt"

	"paddock/app/client"
)

func (m *Mock) SetTimeZone(ctx context.Context, tz string) (string, error) {
	if !client.ValidZone(tz) {
		return "", fmt.Errorf("unknown time zone %q", tz)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.st.zone = tz
	m.notify(client.Change{Kind: "workspace"})
	return tz, nil
}

// mockZone is the mock Hub's 我的时区, set from the first device's zone.
func (m *Mock) mockZone() string {
	if m.st.zone == "" {
		m.st.zone = client.DeviceZone()
	}
	return m.st.zone
}
