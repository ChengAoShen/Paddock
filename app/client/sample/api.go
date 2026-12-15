package sample

import "paddock/app/client"

// The sample is a source as Live is: every *API interface, and the
// workspace's own lists (client/api.go).
var (
	_ client.ProjectSettingsAPI = (*Mock)(nil)
	_ client.ProjectWorktreeAPI = (*Mock)(nil)
	_ client.ReportsAPI         = (*Mock)(nil)
	_ client.Source             = (*Mock)(nil)
	_ client.WorkspaceAPI       = (*Mock)(nil)
	_ client.SessionAPI         = (*Mock)(nil)
	_ client.TeamAPI            = (*Mock)(nil)
	_ client.QuotaRoutingAPI    = (*Mock)(nil)
	_ client.LibraryAPI         = (*Mock)(nil)
	_ client.NodeAPI            = (*Mock)(nil)
	_ client.SettingsAPI        = (*Mock)(nil)
	_ client.HistoryOps         = (*Soak)(nil)
	_ client.WorktreeAPI        = (*Mock)(nil)
)
