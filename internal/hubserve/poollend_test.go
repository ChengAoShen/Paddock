package hubserve

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"paddock/internal/poollend"
	"paddock/internal/relay"
)

type poolStub struct{ served chan struct{} }

func (p poolStub) ServePool(ctx context.Context, ln *relay.LANListener) error {
	close(p.served)
	<-ctx.Done()
	return ctx.Err()
}

func (poolStub) DropPool() {}

// When the sharing port is another program's, the Hub does not share:
// it records why (the gateway reports it) and turns the switch off; once
// the port is free, on again listens, and the record says where.
func TestSharePoolPortTaken(t *testing.T) {
	defer func(d time.Duration) { ShareEvery = d }(ShareEvery)
	ShareEvery = 20 * time.Millisecond
	home := t.TempDir()
	other, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := other.Addr().(*net.TCPAddr).Port
	addr := "127.0.0.1:" + strconv.Itoa(port)
	if err := os.WriteFile(filepath.Join(home, poollend.SettingsFile), []byte(`{"share":true,"share_listen":"`+addr+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	stub := poolStub{served: make(chan struct{})}
	go func() {
		sharePool(ctx, stub, Options{Home: home}, slog.New(slog.NewTextHandler(io.Discard, nil)))
		close(done)
	}()
	wait := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("%s: %+v, on %v", what, poollend.LoadListen(home), poollend.Load(home).On)
			}
		}
	}
	wait("taken", func() bool {
		l := poollend.LoadListen(home)
		return l.InUse && l.Port == port && !poollend.Load(home).On
	})
	other.Close()
	if err := poollend.ClearListen(home); err != nil {
		t.Fatal(err)
	}
	if err := poollend.SetOn(home, true); err != nil {
		t.Fatal(err)
	}
	wait("listening", func() bool { l := poollend.LoadListen(home); return l.Addr != "" && l.Error == "" && l.Port == port })
	<-stub.served
	if err := poollend.SetOn(home, false); err != nil {
		t.Fatal(err)
	}
	wait("stopped", func() bool { return poollend.LoadListen(home) == (poollend.Listen{}) })
	cancel()
	<-done
}

type poolFails struct{}

func (poolFails) ServePool(context.Context, *relay.LANListener) error {
	return errors.New("accept tcp: too many open files")
}

func (poolFails) DropPool() {}

// A listener that fails after it started is reported the same way, and
// sharing goes off.
func TestSharePoolListenerFails(t *testing.T) {
	defer func(d time.Duration) { ShareEvery = d }(ShareEvery)
	ShareEvery = 20 * time.Millisecond
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, poollend.SettingsFile), []byte(`{"share":true,"share_listen":"127.0.0.1:0"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go sharePool(ctx, poolFails{}, Options{Home: home}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		l := poollend.LoadListen(home)
		if l.Error != "" && !l.InUse && !poollend.Load(home).On {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("%+v, on %v", l, poollend.Load(home).On)
		}
	}
}

// With the gateway in this process (poollend.SwitchHere), the switch is
// heard as it is written: no read of the file on a timer (both an hour).
func TestSharePoolHearsTheSwitch(t *testing.T) {
	defer func(e, s time.Duration) { ShareEvery, ShareSafety = e, s }(ShareEvery, ShareSafety)
	ShareEvery, ShareSafety = time.Hour, time.Hour
	defer poollend.SwitchHere()()
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, poollend.SettingsFile), []byte(`{"share_listen":"127.0.0.1:0"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	stub := poolStub{served: make(chan struct{})}
	go func() {
		sharePool(ctx, stub, Options{Home: home}, slog.New(slog.NewTextHandler(io.Discard, nil)))
		close(done)
	}()
	defer func() { cancel(); <-done }()
	time.Sleep(50 * time.Millisecond) // the first read: off
	if err := poollend.SetOn(home, true); err != nil {
		t.Fatal(err)
	}
	select {
	case <-stub.served:
	case <-time.After(2 * time.Second):
		t.Fatalf("not listening: %+v", poollend.LoadListen(home))
	}
}
