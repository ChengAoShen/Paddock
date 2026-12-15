package sample

import (
	"context"

	"paddock/app/client"
)

func (m *Mock) SetStorageLimits(ctx context.Context, l client.StorageLimits) error { return nil }

// The sample's storage: made-up sizes; cleaning removes nothing.
func (m *Mock) Storage(ctx context.Context) (client.Storage, error) {
	return client.Storage{Worktrees: 820 << 20, WorktreeCount: 4, Sessions: 96 << 20, Deliverables: 14 << 20, Temp: 3 << 20,
		Database: 31 << 20, Accounts: 26 << 20, Browser: 180 << 20,
		LogKeepDays: 90, LogMaxMB: 20 << 10, AttachmentsMaxMB: 4 << 10}, nil
}

func (m *Mock) CleanUp(ctx context.Context) (client.CleanupResult, error) {
	return client.CleanupResult{Worktrees: []client.MemberWorktree{}}, nil
}
