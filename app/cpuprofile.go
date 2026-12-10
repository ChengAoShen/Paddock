package main

import (
	"log"
	"net"
	"net/http"
	httppprof "net/http/pprof"
	"os"
	"os/signal"
	"runtime/pprof"
	"syscall"
)

// profileCPU is for finding where the app's CPU goes; unset, it does
// nothing.
//
//   - PADDOCK_CPUPROFILE=<file> writes a CPU profile of the whole run,
//     flushed when the app gets SIGINT or SIGTERM (or quits through
//     stopCPUProfile).
//   - PADDOCK_PPROF=<port> serves net/http/pprof on 127.0.0.1:<port> only
//     (go tool pprof http://127.0.0.1:<port>/debug/pprof/profile?seconds=30).
func profileCPU() {
	if file := os.Getenv("PADDOCK_CPUPROFILE"); file != "" {
		f, err := os.Create(file)
		if err != nil {
			log.Printf("cpu profile: %v", err)
		} else if err := pprof.StartCPUProfile(f); err != nil {
			log.Printf("cpu profile: %v", err)
			_ = f.Close()
		} else {
			cpuFile = f
			ch := make(chan os.Signal, 1)
			signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
			go func() {
				<-ch
				stopCPUProfile()
				os.Exit(0)
			}()
		}
	}
	if port := os.Getenv("PADDOCK_PPROF"); port != "" {
		mux := http.NewServeMux()
		mux.HandleFunc("/debug/pprof/", httppprof.Index)
		mux.HandleFunc("/debug/pprof/profile", httppprof.Profile)
		mux.HandleFunc("/debug/pprof/symbol", httppprof.Symbol)
		mux.HandleFunc("/debug/pprof/trace", httppprof.Trace)
		ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", port))
		if err != nil {
			log.Printf("pprof: %v", err)
			return
		}
		go func() { _ = http.Serve(ln, mux) }()
		log.Printf("pprof on http://%s/debug/pprof/", ln.Addr())
	}
}

var cpuFile *os.File

// stopCPUProfile flushes the CPU profile, if one is being written.
func stopCPUProfile() {
	if cpuFile != nil {
		pprof.StopCPUProfile()
		_ = cpuFile.Close()
		cpuFile = nil
	}
}
