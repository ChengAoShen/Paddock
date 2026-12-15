package hubserve

import (
	"context"
	"log/slog"
	"time"

	"paddock/internal/poollend"
	"paddock/internal/relay"
)

// ShareEvery is how often the Hub reads the sharing switch (remote.json's
// "share", which Settings › Privacy writes through the gateway) when the
// gateway runs in another process. With the gateway in this process
// (poollend.SwitchedHere) the Hub hears each switch at once
// (poollend.Switched) and reads the file only every ShareSafety.
var (
	ShareEvery  = 2 * time.Second
	ShareSafety = time.Minute
)

// poolServer serves the machines borrowing the pool (remote.Server).
type poolServer interface {
	ServePool(ctx context.Context, ln *relay.LANListener) error
	DropPool()
}

// sharePool listens for machines borrowing the pool while sharing is on,
// and only then: on, it opens its own listener of the local network
// (poollend.Settings.ListenAddr) and serves the machines paired for it
// there (remote.Server.ServePool); off, it closes it and drops them. What
// its listener does is recorded (poollend.Listen) for the gateway to
// report: the Hub alone knows the port is its own. When it cannot listen
// (the port is another program's) or its listener fails, the switch goes
// off with the reason: on again retries.
func sharePool(ctx context.Context, srv poolServer, o Options, log *slog.Logger) {
	var ln *relay.LANListener
	var cancel context.CancelFunc
	failed := make(chan error, 1)
	stop := func() {
		if ln == nil {
			return
		}
		cancel()
		ln.Close()
		ln = nil
		srv.DropPool()
		log.Info("pool sharing stopped")
	}
	// fail turns sharing off for err (from listening on addr), recorded.
	fail := func(addr string, err error) {
		stop()
		log.Warn("pool sharing cannot listen", "listen", addr, "err", err)
		_ = poollend.SetOn(o.Home, false)
		_ = poollend.SaveListen(o.Home, poollend.Listen{Port: poollend.Port(addr), InUse: poollend.AddrInUse(err), Error: err.Error()})
	}
	defer func() {
		if ln != nil {
			stop()
			_ = poollend.ClearListen(o.Home)
		}
	}()
	if !poollend.Load(o.Home).On && poollend.LoadListen(o.Home).Addr != "" {
		_ = poollend.ClearListen(o.Home) // left by a Hub that did not stop
	}
	shareEvery, shareSafety := ShareEvery, ShareSafety
	switched, stopSwitched := poollend.Switched.Subscribe()
	defer stopSwitched()
	t := time.NewTimer(time.Hour)
	defer t.Stop()
	for {
		s := poollend.Load(o.Home)
		switch {
		case s.On && ln == nil:
			addr := s.ListenAddr(o.Gateway)
			l, err := relay.ListenLAN(addr)
			if err != nil {
				fail(addr, err)
				break
			}
			ln = l
			lctx, c := context.WithCancel(ctx)
			cancel = c
			go func() {
				if err := srv.ServePool(lctx, l); err != nil && lctx.Err() == nil {
					select {
					case failed <- err:
					default:
					}
				}
			}()
			_ = poollend.SaveListen(o.Home, poollend.Listen{Addr: l.Addr().String(), Port: l.Port()})
			log.Info("pool sharing on", "listen", l.Addr().String(), "addrs", Addrs(addr, l.Port()))
		case !s.On && ln != nil:
			stop()
			_ = poollend.ClearListen(o.Home)
		}
		every := shareSafety
		if !poollend.SwitchedHere() {
			every = shareEvery
		}
		t.Reset(every)
		select {
		case <-ctx.Done():
			return
		case err := <-failed:
			if ln != nil {
				fail(ln.Addr().String(), err)
			}
		case <-switched:
		case <-t.C:
		}
	}
}
