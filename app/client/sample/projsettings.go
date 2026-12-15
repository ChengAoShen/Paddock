package sample

import (
	"context"
	"sync"

	"paddock/app/client"
)

// The sample's project settings are kept in memory: every project takes
// messages from other teams until one is turned off.
var mockProjSettings = struct {
	sync.Mutex
	off map[string]bool
}{off: map[string]bool{}}

func (m *Mock) ProjectSettings(ctx context.Context, project string) (client.ProjectSettings, error) {
	mockProjSettings.Lock()
	defer mockProjSettings.Unlock()
	return client.ProjectSettings{AllowOtherTeams: !mockProjSettings.off[project]}, nil
}

func (m *Mock) SetProjectSettings(ctx context.Context, project string, s client.ProjectSettings) (client.ProjectSettings, error) {
	mockProjSettings.Lock()
	mockProjSettings.off[project] = !s.AllowOtherTeams
	mockProjSettings.Unlock()
	return s, nil
}
