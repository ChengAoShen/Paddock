package main

import (
	"log/slog"
	"net"
	"net/http"
	httppprof "net/http/pprof"
	"os"
)

// servePprof serves net/http/pprof for a service (isService) on
// 127.0.0.1:<PADDOCK_PPROF> only, for measuring where memory and CPU go
// (docs/CODE.md, "Memory"). Unset, it does nothing.
//
//	go tool pprof http://127.0.0.1:<port>/debug/pprof/heap
//	curl 'http://127.0.0.1:<port>/debug/pprof/heap?debug=1' | tail -30   (runtime.MemStats)
func servePprof(service bool, log *slog.Logger) {
	port := os.Getenv("PADDOCK_PPROF")
	if !service || port == "" {
		return
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", httppprof.Index)
	mux.HandleFunc("/debug/pprof/profile", httppprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", httppprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", httppprof.Trace)
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		log.Warn("pprof", "err", err)
		return
	}
	go func() { _ = http.Serve(ln, mux) }()
	log.Info("pprof", "addr", "http://"+ln.Addr().String()+"/debug/pprof/")
}
