package hubserve

import (
	"context"
	"log/slog"
	"time"

	"paddock/internal/lanshare"
	"paddock/internal/relay"
	"paddock/internal/remote"
)

// ShareEvery is how often the Hub reads the sharing switch (remote.json's
// "share", which Settings › Privacy writes through the gateway).
var ShareEvery = 2 * time.Second

// sharePool listens for machines borrowing the pool while sharing is on,
// and only then: on, it opens its own listener of the local network
// (lanshare.Settings.ListenAddr) and serves the machines paired for it
// there (remote.Server.ServePool); off, it closes it and drops them.
func sharePool(ctx context.Context, srv *remote.Server, o Options, log *slog.Logger) {
	var ln *relay.LANListener
	var cancel context.CancelFunc
	failed := ""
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
	defer stop()
	t := time.NewTicker(ShareEvery)
	defer t.Stop()
	for {
		s := lanshare.Load(o.Home)
		switch {
		case s.On && ln == nil:
			addr := s.ListenAddr(o.Gateway)
			l, err := relay.ListenLAN(addr)
			if err != nil {
				if failed != err.Error() {
					failed = err.Error()
					log.Warn("pool sharing cannot listen", "listen", addr, "err", err)
				}
				break
			}
			failed = ""
			ln = l
			lctx, c := context.WithCancel(ctx)
			cancel = c
			go func() { _ = srv.ServePool(lctx, l) }()
			log.Info("pool sharing on", "listen", l.Addr().String(), "addrs", Addrs(addr, l.Port()))
		case !s.On && ln != nil:
			stop()
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
