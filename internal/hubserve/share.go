package hubserve

import (
	"context"
	"log/slog"
	"time"

	"paddock/internal/lanshare"
	"paddock/internal/relay"
)

// ShareEvery is how often the Hub reads the sharing switch (remote.json's
// "share", which Settings › Privacy writes through the gateway).
var ShareEvery = 2 * time.Second

// poolServer serves the machines borrowing the pool (remote.Server).
type poolServer interface {
	ServePool(ctx context.Context, ln *relay.LANListener) error
	DropPool()
}

// sharePool listens for machines borrowing the pool while sharing is on,
// and only then: on, it opens its own listener of the local network
// (lanshare.Settings.ListenAddr) and serves the machines paired for it
// there (remote.Server.ServePool); off, it closes it and drops them. What
// its listener does is recorded (lanshare.Listen) for the gateway to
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
		_ = lanshare.SetOn(o.Home, false)
		_ = lanshare.SaveListen(o.Home, lanshare.Listen{Port: lanshare.Port(addr), InUse: lanshare.AddrInUse(err), Error: err.Error()})
	}
	defer func() {
		if ln != nil {
			stop()
			_ = lanshare.ClearListen(o.Home)
		}
	}()
	if !lanshare.Load(o.Home).On && lanshare.LoadListen(o.Home).Addr != "" {
		_ = lanshare.ClearListen(o.Home) // left by a Hub that did not stop
	}
	t := time.NewTicker(ShareEvery)
	defer t.Stop()
	for {
		s := lanshare.Load(o.Home)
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
			_ = lanshare.SaveListen(o.Home, lanshare.Listen{Addr: l.Addr().String(), Port: l.Port()})
			log.Info("pool sharing on", "listen", l.Addr().String(), "addrs", Addrs(addr, l.Port()))
		case !s.On && ln != nil:
			stop()
			_ = lanshare.ClearListen(o.Home)
		}
		select {
		case <-ctx.Done():
			return
		case err := <-failed:
			if ln != nil {
				fail(ln.Addr().String(), err)
			}
		case <-t.C:
		}
	}
}
