package main

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"paddock/app/nui"
	"paddock/internal/remote"
)

// fakeShellUpdates is the toolkit's updater as a test has it.
type fakeShellUpdates struct {
	enabled   bool
	version   string
	installed atomic.Bool
	relaunch  atomic.Int32
	fail      error
}

func (f *fakeShellUpdates) Enabled() bool { return f.enabled }
func (f *fakeShellUpdates) Check(ctx context.Context) (string, func(context.Context, func(int64, int64)) error, error) {
	if f.version == "" {
		return "", nil, nil
	}
	return f.version, func(ctx context.Context, progress func(int64, int64)) error {
		progress(50, 100)
		progress(100, 100)
		if f.fail != nil {
			return f.fail
		}
		f.installed.Store(true)
		return nil
	}, nil
}
func (f *fakeShellUpdates) Relaunch() { f.relaunch.Add(1) }

// The desktop app as the Hub: it installs the signed update with the
// toolkit and relaunches; what it cannot do, it says who does.
func TestAppUpdater(t *testing.T) {
	old := relaunchAfter
	relaunchAfter = 0
	t.Cleanup(func() { relaunchAfter = old })
	f := &fakeShellUpdates{enabled: true, version: "0.0.7"}
	a := appUpdater{u: f, release: "0.0.6", goos: "darwin"}
	c, err := a.Check(context.Background())
	if err != nil || !c.Available || c.Latest != "0.0.7" || c.Current != "0.0.6" || c.Manual != "" {
		t.Fatalf("check %+v %v", c, err)
	}
	var steps []string
	if err := a.Update(context.Background(), func(s remote.UpdateStep) { steps = append(steps, s.Step) }); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(steps, ","); !strings.HasPrefix(got, "downloading") || !strings.Contains(got, "verifying") || !strings.HasSuffix(got, "restarting") {
		t.Fatalf("steps %s", got)
	}
	deadline := time.Now().Add(2 * time.Second)
	for f.relaunch.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !f.installed.Load() || f.relaunch.Load() != 1 {
		t.Fatalf("installed %v, relaunched %d", f.installed.Load(), f.relaunch.Load())
	}

	// a failed install: no relaunch, the Hub stays
	f2 := &fakeShellUpdates{enabled: true, version: "0.0.7", fail: errors.New("the update is not signed with the app's key")}
	if err := (appUpdater{u: f2, release: "0.0.6", goos: "darwin"}).Update(context.Background(), func(remote.UpdateStep) {}); err == nil || !strings.Contains(err.Error(), "signed") {
		t.Fatalf("failed install: %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	if f2.relaunch.Load() != 0 {
		t.Fatal("relaunched after a failed install")
	}

	// up to date
	if c, _ := (appUpdater{u: &fakeShellUpdates{enabled: true}, release: "0.0.7", goos: "darwin"}).Check(context.Background()); c.Available || c.Latest != "0.0.7" {
		t.Fatalf("up to date: %+v", c)
	}
}

func TestAppUpdaterNeedsSomeoneAtTheHub(t *testing.T) {
	t.Setenv("APPIMAGE", "")
	for _, c := range []struct {
		release, goos, want string
	}{
		{"0.0.6", "darwin", "installs the new release from paddock.ing"},
		{"0.0.6", "windows", "installs the new release from paddock.ing"},
		{"0.0.6", "linux", "package manager"},
		{"dev", "darwin", "development build"},
	} {
		a := appUpdater{u: &fakeShellUpdates{enabled: c.release != "0.0.6", version: "0.0.7"}, release: c.release, goos: c.goos}
		got, err := a.Check(context.Background())
		if err != nil || got.Available || !strings.Contains(got.Manual, c.want) {
			t.Errorf("%s/%s: %+v %v", c.release, c.goos, got, err)
		}
		if err := a.Update(context.Background(), func(remote.UpdateStep) {}); err == nil {
			t.Errorf("%s/%s: updated", c.release, c.goos)
		}
	}
	t.Setenv("APPIMAGE", "/x/Paddock.AppImage")
	if c, _ := (appUpdater{u: &fakeShellUpdates{}, release: "0.0.6", goos: "linux"}).Check(context.Background()); !strings.Contains(c.Manual, "AppImage") {
		t.Fatalf("AppImage: %+v", c)
	}
}

// fakeHubLink is the joined Hub's update API as a test plays it.
type fakeHubLink struct {
	statuses []remote.UpdateStatus // in turn; past the end, the link is down
	releases []string              // what the Hub says once back, in turn
	last     *remote.UpdateResult
	n, r     int
}

func (f *fakeHubLink) start(context.Context) (remote.UpdateStatus, error) {
	return remote.UpdateStatus{State: "running", From: "0.0.6", To: "0.0.7"}, nil
}
func (f *fakeHubLink) status(context.Context) (remote.UpdateStatus, error) {
	if f.n < len(f.statuses) {
		f.n++
		return f.statuses[f.n-1], nil
	}
	if f.r > 0 {
		return remote.UpdateStatus{State: "idle", Last: f.last}, nil
	}
	return remote.UpdateStatus{}, errors.New("link down")
}
func (f *fakeHubLink) release(context.Context) (string, error) {
	if f.r < len(f.releases) {
		f.r++
		if f.releases[f.r-1] == "" {
			return "", errors.New("not back yet")
		}
		return f.releases[f.r-1], nil
	}
	return f.releases[len(f.releases)-1], nil
}

// This machine follows the Hub's update: its steps, the link dropping, the
// Hub back on the new version; or why it stayed.
func TestFollowHubUpdate(t *testing.T) {
	old, oldBack := hubUpdateEvery, hubBackWithin
	hubUpdateEvery, hubBackWithin = time.Millisecond, 2*time.Second
	t.Cleanup(func() { hubUpdateEvery, hubBackWithin = old, oldBack })

	f := &fakeHubLink{statuses: []remote.UpdateStatus{
		{State: "running", Step: &remote.UpdateStep{Step: "downloading", Percent: 30}},
		{State: "running", Step: &remote.UpdateStep{Step: "verifying"}},
		{State: "restarting"},
	}, releases: []string{"", "0.0.7"}}
	var steps []string
	v, err := followHubUpdate(context.Background(), f, func(s nui.HubUpdateStep) { steps = append(steps, s.Step) })
	if err != nil || v != "0.0.7" {
		t.Fatalf("%q %v", v, err)
	}
	if got := strings.Join(steps, ","); got != "checking,downloading,verifying,restarting,reconnecting" {
		t.Fatalf("steps %s", got)
	}

	// it failed before restarting
	f = &fakeHubLink{statuses: []remote.UpdateStatus{{State: "failed", Error: "the release's SHA256SUMS is not signed"}}}
	_, err = followHubUpdate(context.Background(), f, func(nui.HubUpdateStep) {})
	var stayed *nui.HubStayed
	if !errors.As(err, &stayed) || stayed.From != "0.0.6" || !strings.Contains(stayed.Reason, "not signed") {
		t.Fatalf("failed: %v", err)
	}

	// it restarted and rolled back
	f = &fakeHubLink{statuses: []remote.UpdateStatus{{State: "restarting"}}, releases: []string{"0.0.6"},
		last: &remote.UpdateResult{From: "0.0.6", To: "0.0.7", Error: "hub did not start on 0.0.7; rolled back to 0.0.6"}}
	_, err = followHubUpdate(context.Background(), f, func(nui.HubUpdateStep) {})
	if !errors.As(err, &stayed) || !strings.Contains(stayed.Reason, "rolled back") {
		t.Fatalf("rolled back: %v", err)
	}

	// it never came back
	f = &fakeHubLink{statuses: []remote.UpdateStatus{{State: "restarting"}}, releases: []string{""}}
	hubBackWithin = 50 * time.Millisecond
	if _, err := followHubUpdate(context.Background(), f, func(nui.HubUpdateStep) {}); err == nil || !strings.Contains(err.Error(), "did not come back") {
		t.Fatalf("never back: %v", err)
	}
}
