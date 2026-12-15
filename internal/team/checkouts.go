package team

import (
	"context"
	"fmt"

	"paddock/internal/agentd"
	"paddock/internal/store"
	"paddock/internal/worktree"
)

// Project checkouts per device (docs/archive/PLAN-旧版.md §10): the store maps each
// project to its path on each machine. Sessions fill it in as they run;
// placing a task on a machine without a checkout clones the repository's
// origin there.

// DeviceOf is a session row's machine: "local" (the Hub) or a node's name.
func DeviceOf(x store.Session) string {
	if remote(x) {
		return x.Device
	}
	return "local"
}

func NormDevice(d string) string {
	if agentd.IsLocalNode(d) {
		return "local"
	}
	return d
}

// recordCheckout notes where a session's repository is checked out on
// its machine (called from the importer: store writes only).
func (h *Hub) recordCheckout(dev string, meta agentd.Meta) {
	if meta.Checkout == "" {
		return
	}
	if _, err := h.db.ProjectForCheckout(NormDevice(dev), meta.Checkout, meta.Remote, "session"); err != nil {
		h.log.Warn("record checkout", "session", meta.ID, "err", err)
	}
}

// RepoOf is the main checkout and origin URL of a session's repository on
// its machine.
func (h *Hub) RepoOf(ctx context.Context, id string) (path, remoteURL string, err error) {
	meta, err := h.m.Session(id)
	if err != nil {
		return "", "", err
	}
	if meta.Checkout != "" {
		return meta.Checkout, meta.Remote, nil
	}
	g, err := h.m.Git(ctx, id)
	if err != nil {
		return "", "", err
	}
	if !g.Repo {
		return "", "", fmt.Errorf("session %s is not in a git repository", id)
	}
	return g.Main, g.Remote, nil
}

// CheckoutOn finds the project's checkout on device: the project is the
// one of the repository checked out at path (with origin remoteURL) on
// from. Without one, the repository is cloned there from its origin.
func (h *Hub) CheckoutOn(ctx context.Context, from, path, remoteURL, dev string) (string, error) {
	from, dev = NormDevice(from), NormDevice(dev)
	if from == dev {
		return path, nil
	}
	p, err := h.db.ProjectForCheckout(from, path, remoteURL, "session")
	if err != nil {
		return "", err
	}
	if c, err := h.db.Checkout(p.ID, dev); err == nil {
		return c.Path, nil
	}
	if remoteURL == "" {
		if cs, _ := h.db.Checkouts(p.ID); len(cs) > 0 {
			for _, c := range cs {
				remoteURL = FirstNonEmpty(remoteURL, c.Remote)
			}
		}
	}
	if remoteURL == "" {
		return "", fmt.Errorf("project %s has no checkout on %s and no remote to clone it from; give the directory there (dir)", p.Name, dev)
	}
	node := dev
	if dev == "local" {
		node = ""
	}
	res, err := h.m.Clone(ctx, node, agentd.CloneRequest{URL: remoteURL})
	if err != nil {
		return "", fmt.Errorf("no checkout of %s on %s, and cloning %s there failed: %w", p.Name, dev, remoteURL, err)
	}
	if err := h.db.SetCheckout(store.Checkout{Project: p.ID, Device: dev, Path: res.Path, Remote: remoteURL, Source: "clone"}); err != nil {
		return "", err
	}
	h.log.Info("project checked out on device", "project", p.Name, "device", dev, "path", res.Path, "existed", res.Existed)
	return res.Path, nil
}

// localCheckoutOn maps a directory on the Hub to the project's checkout
// on dev (cloning there if needed); dir unchanged when it is not in a git
// repository.
func (h *Hub) localCheckoutOn(ctx context.Context, dir, dev string) (string, error) {
	if NormDevice(dev) == "local" || !worktree.IsRepo(dir) {
		return dir, nil
	}
	main, err := worktree.MainRoot(dir)
	if err != nil {
		return dir, nil
	}
	return h.CheckoutOn(ctx, "local", main, worktree.RemoteURL(main), dev)
}
