package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"time"

	"github.com/egoist/mygo"

	"paddock/app/nui"
	"paddock/internal/nodes"
	"paddock/internal/relver"
	"paddock/internal/remote"
)

// appRelease is this app's Paddock release (0.0.6), "dev" for a
// development build, which is never compared as older or newer.
func appRelease() string {
	if mygo.IsDev() {
		return "dev"
	}
	return nodes.ReleaseName(mygo.App.Version())
}

// ── This app as the Hub, updated from a device ──────────────

// shellUpdates is the toolkit's updater as the Hub uses it; a test gives
// another.
type shellUpdates interface {
	// Enabled: the app can replace itself where it is installed.
	Enabled() bool
	// Check is the newer version and how to install it; "" when this is
	// the latest.
	Check(ctx context.Context) (version string, install func(ctx context.Context, progress func(done, total int64)) error, err error)
	// Relaunch quits and starts the version installed.
	Relaunch()
}

type mygoUpdates struct{}

func (mygoUpdates) Enabled() bool { return mygo.Updater.Enabled() }

func (mygoUpdates) Check(ctx context.Context) (string, func(context.Context, func(int64, int64)) error, error) {
	up, err := mygo.Updater.Check(ctx)
	if err != nil || up == nil {
		return "", nil, err
	}
	return up.Version, func(ctx context.Context, progress func(int64, int64)) error { return up.Install(ctx, progress) }, nil
}

func (mygoUpdates) Relaunch() { quitAsked.Store(true); mygo.App.Relaunch() } // asked before the update

// relaunchAfter is how long the Hub waits before it relaunches, so that
// the device hears it is restarting.
var relaunchAfter = 1500 * time.Millisecond

// appUpdater updates the desktop app hosting the Hub, with the toolkit's
// signed updater: the app's own feed (updates in mygo.json), each archive
// checked with the key built into the app. Nothing comes from the device.
type appUpdater struct {
	u       shellUpdates
	release string
	goos    string
}

func newAppUpdater() appUpdater {
	return appUpdater{u: mygoUpdates{}, release: appRelease(), goos: runtime.GOOS}
}

// manual says what someone at the Hub does when the app cannot replace
// itself.
func (a appUpdater) manual() string {
	switch {
	case relver.IsDev(a.release):
		return "This Hub runs a development build of Paddock: build it again from its source."
	case a.goos == "linux" && os.Getenv("APPIMAGE") != "":
		return "Someone at the Hub downloads the new Paddock AppImage from paddock.ing."
	case a.goos == "linux":
		return "Someone at the Hub updates Paddock with the package manager that installed it."
	}
	return "Paddock cannot replace itself where it is installed: someone at the Hub installs the new release from paddock.ing."
}

func (a appUpdater) Check(ctx context.Context) (remote.UpdateCheck, error) {
	c := remote.UpdateCheck{Current: a.release}
	if relver.IsDev(a.release) || !a.u.Enabled() {
		c.Manual = a.manual()
		return c, nil
	}
	v, _, err := a.u.Check(ctx)
	if err != nil {
		return c, err
	}
	c.Latest, c.Available = nodes.ReleaseName(v), v != ""
	if v == "" {
		c.Latest = a.release
	}
	return c, nil
}

func (a appUpdater) Update(ctx context.Context, progress func(remote.UpdateStep)) error {
	if relver.IsDev(a.release) || !a.u.Enabled() {
		return errors.New(a.manual())
	}
	v, install, err := a.u.Check(ctx)
	if err != nil {
		return err
	}
	if v == "" {
		return fmt.Errorf("this Hub already runs the latest release (%s)", a.release)
	}
	progress(remote.UpdateStep{Step: remote.StepDownloading})
	last := -1
	// The toolkit checks each archive's signature as it downloads it.
	err = install(ctx, func(done, total int64) {
		if total > 0 {
			if pct := int(done * 100 / total); pct/5 != last/5 {
				last = pct
				progress(remote.UpdateStep{Step: remote.StepDownloading, Percent: pct})
			}
			if done >= total {
				progress(remote.UpdateStep{Step: remote.StepVerifying})
			}
		}
	})
	if err != nil {
		return err
	}
	progress(remote.UpdateStep{Step: remote.StepRestarting})
	go func() {
		time.Sleep(relaunchAfter)
		a.u.Relaunch()
	}()
	return nil
}

// ── The Hub this machine joined, updated from here ──────────

// hubUpdateEvery is how often the update's progress is asked.
var hubUpdateEvery = 700 * time.Millisecond

// hubBackWithin is how long the Hub has to come back on the new version.
var hubBackWithin = 4 * time.Minute

// HubUpdateInfo asks the Hub this machine joined about updating itself.
func (s *Shell) HubUpdateInfo() (nui.HubUpdateInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	c, err := joinedHub(ctx)
	if err != nil {
		return nui.HubUpdateInfo{}, err
	}
	if c == nil {
		return nui.HubUpdateInfo{}, errors.New("this machine is the Hub")
	}
	info, err := c.HubUpdate(ctx, false)
	if err != nil {
		return nui.HubUpdateInfo{}, hubErr(err)
	}
	return nui.HubUpdateInfo{Current: info.Current, Latest: info.Latest, Available: info.Available, CanUpdate: info.CanUpdate,
		Manual: info.Manual, Running: info.Running, Error: info.Error}, nil
}

// UpdateHub asks the joined Hub to update itself and follows it until it
// is back on the new version, or says why it is not.
func (s *Shell) UpdateHub(step func(nui.HubUpdateStep)) (string, error) {
	return followHubUpdate(context.Background(), hubLinkUpdates{}, step)
}

// hubUpdates is the joined Hub's update API (remote.Client), and
// reconnecting to it.
type hubUpdates interface {
	start(ctx context.Context) (remote.UpdateStatus, error)
	status(ctx context.Context) (remote.UpdateStatus, error)
	release(ctx context.Context) (string, error)
}

type hubLinkUpdates struct{}

func (hubLinkUpdates) client(ctx context.Context) (*remote.Client, error) {
	c, err := joinedHub(ctx)
	if err == nil && c == nil {
		err = errors.New("this machine is the Hub")
	}
	return c, err
}

func (h hubLinkUpdates) start(ctx context.Context) (remote.UpdateStatus, error) {
	c, err := h.client(ctx)
	if err != nil {
		return remote.UpdateStatus{}, err
	}
	st, err := c.StartHubUpdate(ctx)
	return st, hubErr(err)
}

func (h hubLinkUpdates) status(ctx context.Context) (remote.UpdateStatus, error) {
	c, err := h.client(ctx)
	if err != nil {
		return remote.UpdateStatus{}, err
	}
	return c.HubUpdateStatus(ctx)
}

// release reconnects when the link dropped (the Hub restarted) and asks
// the Hub its version.
func (h hubLinkUpdates) release(ctx context.Context) (string, error) {
	c, err := h.client(ctx)
	if err != nil {
		return "", err
	}
	w, err := c.Whoami(ctx)
	if err != nil {
		link.close() // a fresh connection next time
		return "", err
	}
	return w.Hub.Release, nil
}

// followHubUpdate starts the update and reports its steps until the Hub
// is back on the version it went to (returned).
func followHubUpdate(ctx context.Context, h hubUpdates, step func(nui.HubUpdateStep)) (string, error) {
	st, err := h.start(ctx)
	if err != nil {
		return "", err
	}
	from, to := st.From, st.To
	step(nui.HubUpdateStep{Step: "checking"})
	deadline := time.Now().Add(hubBackWithin)
	restarting := false
	for time.Now().Before(deadline) {
		time.Sleep(hubUpdateEvery)
		if !restarting {
			sctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			st, err := h.status(sctx)
			cancel()
			switch {
			case err != nil:
				// the link dropped: the Hub is restarting
				restarting = true
				step(nui.HubUpdateStep{Step: "reconnecting"})
			case st.State == "failed":
				return "", &nui.HubStayed{From: from, Reason: st.Error}
			case st.State == "restarting":
				restarting = true
				step(nui.HubUpdateStep{Step: "restarting"})
			case st.Step != nil:
				step(nui.HubUpdateStep{Step: st.Step.Step, Percent: st.Step.Percent})
			}
			continue
		}
		sctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		v, err := h.release(sctx)
		cancel()
		if err != nil {
			step(nui.HubUpdateStep{Step: "reconnecting"})
			continue
		}
		if nodes.ReleaseName(v) == nodes.ReleaseName(to) {
			return to, nil
		}
		// back, but not on the new version: a rollback says why
		sctx, cancel = context.WithTimeout(ctx, 10*time.Second)
		st, err := h.status(sctx)
		cancel()
		if err == nil && st.Last != nil && st.Last.To == to && !st.Last.OK {
			return "", &nui.HubStayed{From: from, Reason: st.Last.Error}
		}
	}
	return "", fmt.Errorf("the Hub did not come back on %s within %v", to, hubBackWithin)
}
