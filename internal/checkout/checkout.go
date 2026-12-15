// Package checkout is where the Hub's repositories are on disk and how
// their worktrees live (docs/WORKTREES.md): where each project is checked
// out per device (GET /v1/checkouts; cloning one on a machine is that
// machine's agentd's POST /v1/checkouts, which every node serves with or
// without a team layer), a project's worktrees and setup command, the
// person's actions on a worktree (archive, delete, pin), the auto-clean
// rules and the housekeeping that applies them with the storage limits.
//
// It is a part of the team layer (team.Part): the core keeps the rules'
// settings (team.ReclaimSettings), a member's worktree (team.MemberWorktree)
// and where a session runs (team.CheckoutOn).
package checkout

import (
	"context"
	"net/http"

	"paddock/internal/team"
)

// Svc is the checkout part.
type Svc struct {
	h *team.Hub
	// housekept closes when the housekeeping loop has stopped.
	housekept chan struct{}
}

// New is the checkout part, for team.Options.Parts.
func New() *Svc { return &Svc{housekept: make(chan struct{})} }

// Of is the checkout part installed on h (nil when none is).
func Of(h *team.Hub) *Svc { return team.PartOf[*Svc](h) }

// Attach installs the part: its routes, a project's setup command for
// agentd's new worktrees, archiving for the core, and the housekeeping
// loop once the Hub is up.
func (svc *Svc) Attach(h *team.Hub) error {
	svc.h = h
	h.Manager().SetWorktreeSetup(svc.setupCommandFor) // wtlife.go: a project's setup command
	h.HandleArchive(func(ctx context.Context, id string, confirm bool) error {
		_, err := svc.ArchiveWorktree(ctx, id, confirm)
		return err
	})
	h.HandleRoutes(func(mux *http.ServeMux) {
		svc.checkoutRoutes(mux)
		svc.housekeepRoutes(mux) // housekeep.go: storage overview, clean up now
		svc.worktreeRoutes(mux)  // wtlife.go: worktree rules preview, history, archive, delete, pin, project setup
	})
	h.OnStart(func() { go svc.housekeepLoop() }) // housekeep.go: old worktrees, temporary files
	h.OnClose(func() { <-svc.housekept })
	return nil
}
