package team

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"paddock/internal/agentd"
	"paddock/internal/store"
	"paddock/internal/worktree"
)

// Project checkouts per device (docs/archive/PLAN-旧版.md §10): the store maps each
// project to its path on each machine. Sessions fill it in as they run;
// placing a task on a machine without a checkout clones the repository's
// origin there.

// device is a session row's machine: "local" (the Hub) or a node's name.
func device(x store.Session) string {
	if remote(x) {
		return x.Device
	}
	return "local"
}

func normDevice(d string) string {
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
	if _, err := h.db.ProjectForCheckout(normDevice(dev), meta.Checkout, meta.Remote, "session"); err != nil {
		h.log.Warn("record checkout", "session", meta.ID, "err", err)
	}
}

// repoOf is the main checkout and origin URL of a session's repository on
// its machine.
func (h *Hub) repoOf(ctx context.Context, id string) (path, remoteURL string, err error) {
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

// checkoutOn finds the project's checkout on device: the project is the
// one of the repository checked out at path (with origin remoteURL) on
// from. Without one, the repository is cloned there from its origin.
func (h *Hub) checkoutOn(ctx context.Context, from, path, remoteURL, dev string) (string, error) {
	from, dev = normDevice(from), normDevice(dev)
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
				remoteURL = firstNonEmpty(remoteURL, c.Remote)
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
	if normDevice(dev) == "local" || !worktree.IsRepo(dir) {
		return dir, nil
	}
	main, err := worktree.MainRoot(dir)
	if err != nil {
		return dir, nil
	}
	return h.checkoutOn(ctx, "local", main, worktree.RemoteURL(main), dev)
}

// CheckoutRequest records a checkout by hand (PUT /v1/projects/{id}/checkouts/{device}).
type CheckoutRequest struct {
	Path   string `json:"path"`
	Remote string `json:"remote,omitempty"`
	// Clone clones the project's repository on the device instead (path
	// optional: where to clone).
	Clone bool `json:"clone,omitempty"`
}

func (h *Hub) checkoutRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/checkouts", func(w http.ResponseWriter, r *http.Request) {
		v, err := h.db.Checkouts(r.URL.Query().Get("project"))
		reply(w, v, err)
	})
	mux.HandleFunc("GET /v1/projects/{id}/checkouts", func(w http.ResponseWriter, r *http.Request) {
		if _, err := h.db.Project(r.PathValue("id")); err != nil {
			reply(w, nil, notFound(err))
			return
		}
		v, err := h.db.Checkouts(r.PathValue("id"))
		reply(w, v, err)
	})
	mux.HandleFunc("PUT /v1/projects/{id}/checkouts/{device}", func(w http.ResponseWriter, r *http.Request) {
		p, err := h.db.Project(r.PathValue("id"))
		if err != nil {
			reply(w, nil, notFound(err))
			return
		}
		var req CheckoutRequest
		if !decode(w, r, &req) {
			return
		}
		dev := normDevice(r.PathValue("device"))
		c := store.Checkout{Project: p.ID, Device: dev, Path: req.Path, Remote: req.Remote, Source: "manual"}
		if req.Clone {
			url := req.Remote
			if url == "" {
				cs, _ := h.db.Checkouts(p.ID)
				for _, x := range cs {
					url = firstNonEmpty(url, x.Remote)
				}
			}
			if url == "" {
				reply(w, nil, badRequest(errors.New("the project has no known remote; give remote")))
				return
			}
			node := dev
			if dev == "local" {
				node = ""
			}
			res, err := h.m.Clone(r.Context(), node, agentd.CloneRequest{URL: url, Dir: req.Path})
			if err != nil {
				reply(w, nil, err)
				return
			}
			c.Path, c.Remote, c.Source = res.Path, url, "clone"
		}
		if c.Path == "" {
			reply(w, nil, badRequest(errors.New("give the path (or clone: true)")))
			return
		}
		if err := h.db.SetCheckout(c); err != nil {
			reply(w, nil, err)
			return
		}
		got, err := h.db.Checkout(p.ID, dev)
		reply(w, got, err)
	})
	mux.HandleFunc("DELETE /v1/projects/{id}/checkouts/{device}", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]bool{"ok": true}, h.db.DeleteCheckout(r.PathValue("id"), normDevice(r.PathValue("device"))))
	})
}
