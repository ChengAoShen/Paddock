package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"paddock/internal/hubserve"
	"paddock/internal/localhost"
)

// serviceName is a part's name in the service records (selfupdate).
func serviceName(p localhost.Part) string {
	switch p {
	case localhost.Gateway:
		return "gateway"
	case localhost.Agentd:
		return "agentd"
	}
	return "hub"
}

// serveParts starts o's parts in this process (internal/localhost, the
// same assembly the desktop app runs) and serves until a signal, or
// until the devices' Hub stops. One part alone is Strict: its port taken
// is an error, as it always was. Several (`paddock hub start`) use what
// already serves and start the rest; nothing to start is an error. It
// prints each part's address as it serves.
//
// The process is recorded once for `paddock update`, under the last part
// it serves: that port opens last, so once it serves, all of them do.
func serveParts(log *slog.Logger, o localhost.Options) {
	o.Log = log
	o.Version, o.SelfCLI = version, true
	o.NodePort = envPort("PADDOCK_NODE_PORT")
	o.NodeGatewayPort = envPort("PADDOCK_NODE_GATEWAY_PORT")
	single := o.Parts == localhost.Gateway || o.Parts == localhost.Agentd || o.Parts == localhost.Hub
	o.Strict = single
	var last localhost.Part
	var lastAddr string
	o.Serving = func(p localhost.Part, addr string) {
		last, lastAddr = p, addr
		fmt.Printf("  %-8s %s\n", partName(p), addr)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	s, err := localhost.Start(o)
	if err != nil && (single || s == nil || last == 0) {
		if s != nil {
			s.Close()
		}
		var busy *hubserve.BusyError
		if errors.As(err, &busy) {
			fatal("%v: it serves paired devices already (pairing, devices and pushes work through it); quit it first to run the Hub here", busy)
		}
		fatal("%v", err)
	}
	if err != nil {
		log.Warn("some services did not start", "err", err)
	}
	if last == 0 {
		fatal("every service asked for already runs on this machine")
	}
	recordService(log, serviceName(last), lastAddr)
	fmt.Println("Serving; Ctrl-C or paddock hub stop ends it.")
	var hubDone <-chan struct{}
	if s.Hub != nil {
		hubDone = s.Hub.Done()
	}
	select {
	case <-ctx.Done():
	case <-hubDone:
		if err := s.Hub.Err(); err != nil {
			s.Close()
			fatal("hub: %v", err)
		}
	}
	s.Close()
}

// partName is a part as hub start --only names it.
func partName(p localhost.Part) string {
	switch p {
	case localhost.Gateway:
		return "gateway"
	case localhost.Agentd:
		return "agents"
	}
	return "devices"
}

func envPort(name string) int {
	p, _ := strconv.Atoi(os.Getenv(name))
	return p
}
