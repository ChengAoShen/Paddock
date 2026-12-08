package main

// Remote access commands:
//
//	paddock hub [--listen :3537] [--relay URL]   serve paired devices (LAN + relay)
//	paddock pair [--perm approve] [--name N]     show a pairing QR code and wait
//	paddock devices                              list paired devices
//	paddock devices revoke|rm|perm|rename ID …   manage one
//	paddock join URL [--name N]                  pair this machine with a Hub, as a client
//	paddock remote [--via lan|relay] URL|ping    call a paired Hub (e.g. http://agentd/v1/sessions)
//	paddock remote hubs                          list the Hubs this machine is paired with
//
// Settings for the hub live in remote.json under the Paddock home:
// {"relay": "wss://relay.example.com", "listen": ":3537"}; flags override,
// and PADDOCK_RELAY sets the relay too. With neither, the relay is
// relay.DefaultURL (wss://relay.paddock.ing); "off" turns it off.

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"rsc.io/qr"

	"paddock/internal/agentd"
	"paddock/internal/config"
	"paddock/internal/pairing"
	"paddock/internal/relay"
	"paddock/internal/remote"
)

func init() {
	register("hub", "serve paired phones and laptops (LAN + relay)", runHub)
	register("pair", "show a QR code to pair a phone or laptop", runPair)
	register("devices", "list or revoke paired devices", runDevices)
	register("join", "pair this machine with a Hub", runJoin)
	register("remote", "call a paired Hub's API", runRemote)
}

type remoteSettings struct {
	Relay  string `json:"relay,omitempty"`
	Listen string `json:"listen,omitempty"`
}

func loadRemoteSettings() remoteSettings {
	var s remoteSettings
	if b, err := os.ReadFile(filepath.Join(config.Home(), "remote.json")); err == nil {
		if err := json.Unmarshal(b, &s); err != nil {
			fatal("remote.json: %v", err)
		}
	}
	if v := os.Getenv("PADDOCK_RELAY"); v != "" {
		s.Relay = v
	}
	s.Relay = relay.URL(s.Relay)
	if s.Listen == "" {
		s.Listen = ":" + strconv.Itoa(relay.DefaultLANPort)
	}
	return s
}

// relayFlag reads a --relay value: empty, "off" or "none" is no relay.
func relayFlag(v string) string {
	if v == "" {
		return ""
	}
	return relay.URL(v)
}

// hubAddrs is where devices can dial the hub: the listen address itself
// if it names a host, else every LAN / private-network address.
func hubAddrs(listen string, port int) []string {
	host, _, _ := net.SplitHostPort(listen)
	if ip := net.ParseIP(host); host != "" && (ip == nil || !ip.IsUnspecified()) {
		return []string{net.JoinHostPort(host, strconv.Itoa(port))}
	}
	return relay.Addresses(port)
}

func listenPort(listen string) int {
	_, p, err := net.SplitHostPort(listen)
	if err != nil {
		return relay.DefaultLANPort
	}
	n, _ := strconv.Atoi(p)
	return n
}

// hubRunning reports whether a hub already listens on this machine.
func hubRunning(port int) bool {
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 300*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

func runHub(cfg *config.Config, log *slog.Logger, args []string) {
	st := loadRemoteSettings()
	fs := flag.NewFlagSet("hub", flag.ExitOnError)
	listen := fs.String("listen", st.Listen, "LAN/private-network address for devices")
	relayURL := fs.String("relay", st.Relay, "relay base URL (wss://…); empty or off disables the relay")
	agentdAddr := fs.String("agentd", agentd.DefaultListen, "agentd address to serve to devices")
	noMDNS := fs.Bool("no-mdns", false, "do not advertise on the local network")
	_ = fs.Parse(args)
	*relayURL = relayFlag(*relayURL)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := serveHub(ctx, cfg, log, *listen, *relayURL, *agentdAddr, !*noMDNS, nil); err != nil && ctx.Err() == nil {
		fatal("hub: %v", err)
	}
}

// serveHub runs the Hub side until ctx ends. ready, if set, is closed once
// the LAN listener is up.
func serveHub(ctx context.Context, cfg *config.Config, log *slog.Logger, listen, relayURL, agentdAddr string, mdns bool, ready chan<- struct{}) error {
	home := config.Home()
	hub, err := pairing.LoadOrCreateHub(home)
	if err != nil {
		return err
	}
	reg := pairing.OpenRegistry(home)
	ln, err := relay.ListenLAN(listen)
	if err != nil {
		return fmt.Errorf("listen %s: %w", listen, err)
	}
	port := ln.Port()
	if mdns {
		if err := ln.Advertise(hub.ID()); err != nil {
			log.Warn("mDNS advertising unavailable", "err", err)
		}
	}
	srv := remote.NewServer(remote.ServerOptions{
		Hub: hub, Registry: reg, Log: log, Relay: relayURL,
		Addrs: func() []string { return hubAddrs(listen, port) },
	})
	defer srv.Close()
	srv.Proxy(remote.ServiceAgentd, agentdAddr, remote.AgentdPolicy)
	srv.Proxy(remote.ServiceGateway, cfg.Listen, remote.GatewayPolicy)
	// Terminals: full devices type, view-only ones watch (TermService).
	srv.HandleStream(remote.ServiceTerm, pairing.PermView, remote.TermService(agentdAddr))

	errc := make(chan error, 3)
	go func() { errc <- srv.ServeLAN(ctx, ln) }()
	go srv.Watch(ctx)
	if relayURL != "" {
		link, err := relay.NewHubLink(relay.HubOptions{Relay: relayURL, HubID: hub.ID(), Log: log,
			Token: func() string { return hub.IssueToken("hub", pairing.HubTokenTTL) }})
		if err != nil {
			return err
		}
		go link.Run(ctx)
		go srv.ServeRelay(ctx, link)
	}
	go watchApprovals(ctx, srv, agentdAddr, log)
	log.Info("hub serving", "id", hub.ID(), "name", hub.Name, "listen", ln.Addr().String(), "relay", relayURL, "addrs", hubAddrs(listen, port))
	if ready != nil {
		close(ready)
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-errc:
		return err
	}
}

// watchApprovals notifies devices when approvals start waiting in agentd.
func watchApprovals(ctx context.Context, srv *remote.Server, agentdAddr string, log *slog.Logger) {
	c := remote.Local(remote.LocalOptions{Agentd: agentdAddr})
	last := 0
	t := time.NewTicker(3 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		var pending []json.RawMessage
		rctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		err := c.Get(rctx, "http://agentd/v1/approvals", &pending)
		cancel()
		if err != nil {
			continue
		}
		if n := len(pending); n > last {
			body := "1 approval waiting"
			if n > 1 {
				body = fmt.Sprintf("%d approvals waiting", n)
			}
			nctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			reached, err := srv.Notify(nctx, remote.Notification{Title: "Paddock", Body: body, Badge: n, Collapse: "approvals", Need: pairing.PermApprove})
			cancel()
			log.Info("approvals waiting", "count", n, "notified", reached, "err", err)
		}
		last = len(pending)
	}
}

func runPair(cfg *config.Config, log *slog.Logger, args []string) {
	st := loadRemoteSettings()
	fs := flag.NewFlagSet("pair", flag.ExitOnError)
	permS := fs.String("perm", "approve", "what the device may do: view | approve | full")
	name := fs.String("name", "", "suggested device name")
	ttl := fs.Duration("ttl", 10*time.Minute, "how long the code stays valid")
	relayURL := fs.String("relay", st.Relay, "relay base URL")
	listen := fs.String("listen", st.Listen, "hub LAN address (used if no hub is running)")
	asJSON := fs.Bool("json", false, "print the offer as JSON and exit")
	noWait := fs.Bool("no-wait", false, "print the code and exit")
	_ = fs.Parse(args)
	*relayURL = relayFlag(*relayURL)
	perm, err := pairing.ParsePerm(*permS)
	if err != nil {
		fatal("%v", err)
	}
	home := config.Home()
	hub, err := pairing.LoadOrCreateHub(home)
	if err != nil {
		fatal("%v", err)
	}
	port := listenPort(*listen)
	reg := pairing.OpenRegistry(home)
	off, err := reg.CreateOffer(hub, pairing.OfferOptions{TTL: *ttl, Perm: perm, Name: *name, Addrs: hubAddrs(*listen, port), Relay: *relayURL})
	if err != nil {
		fatal("%v", err)
	}
	if *asJSON {
		out, _ := json.Marshal(map[string]any{"url": off.URL(), "offer": off.ID, "expires": off.Expires})
		fmt.Println(string(out))
		return
	}
	printQR(os.Stdout, off.URL())
	fmt.Printf("\nScan with the Paddock app, or on another computer run:\n  paddock join '%s'\n\n", off.URL())
	fmt.Printf("Permission: %s · valid until %s · hub %s\n", perm, time.Unix(off.Expires, 0).Format("15:04"), hub.Name)
	if len(off.Addrs) > 0 {
		fmt.Printf("Direct: %s\n", strings.Join(off.Addrs, ", "))
	}
	if off.Relay != "" {
		fmt.Printf("Relay:  %s\n", off.Relay)
	} else {
		fmt.Println("Relay:  none (same network or private network only; remote.json or --relay turned it off)")
	}
	if *noWait {
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithDeadline(ctx, time.Unix(off.Expires, 0))
	defer cancel()
	if !hubRunning(port) {
		fmt.Println("\nNo hub is running here; serving until paired (run `paddock hub` to keep serving).")
		quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
		ready := make(chan struct{})
		go func() {
			if err := serveHub(ctx, cfg, quiet, *listen, *relayURL, agentd.DefaultListen, true, ready); err != nil && ctx.Err() == nil {
				fatal("hub: %v", err)
			}
		}()
		select {
		case <-ready:
		case <-ctx.Done():
		}
	}
	fmt.Print("\nWaiting for the device… ")
	for {
		select {
		case <-ctx.Done():
			fmt.Println("the code expired.")
			os.Exit(1)
		case <-time.After(500 * time.Millisecond):
		}
		id, _ := reg.OfferDevice(off.ID)
		if id == "" {
			continue
		}
		d, err := reg.Device(id)
		if err != nil {
			continue
		}
		fmt.Printf("paired: %s (%s, %s)\n", d.Name, d.ID, d.Perm)
		time.Sleep(time.Second) // let the hub finish its reply
		return
	}
}

// printQR draws a QR code with half-block characters and explicit colours
// (dark modules on a light background, whatever the terminal theme).
func printQR(w io.Writer, text string) {
	code, err := qr.Encode(text, qr.L)
	if err != nil {
		fmt.Fprintf(w, "(QR code unavailable: %v)\n", err)
		return
	}
	const quiet = 2
	n := code.Size + 2*quiet
	black := func(x, y int) bool {
		x, y = x-quiet, y-quiet
		return x >= 0 && y >= 0 && x < code.Size && y < code.Size && code.Black(x, y)
	}
	color := func(dark bool, fg bool) string {
		switch {
		case dark && fg:
			return "30"
		case dark:
			return "40"
		case fg:
			return "97"
		default:
			return "107"
		}
	}
	var b strings.Builder
	for y := 0; y < n; y += 2 {
		prev := ""
		for x := 0; x < n; x++ {
			top, bottom := black(x, y), y+1 < n && black(x, y+1)
			if sgr := color(top, true) + ";" + color(bottom, false); sgr != prev {
				fmt.Fprintf(&b, "\x1b[%sm", sgr)
				prev = sgr
			}
			b.WriteString("▀")
		}
		b.WriteString("\x1b[0m\n")
	}
	io.WriteString(w, b.String())
}

func runDevices(cfg *config.Config, log *slog.Logger, args []string) {
	reg := pairing.OpenRegistry(config.Home())
	if len(args) == 0 || args[0] == "list" {
		list, err := reg.Devices()
		if err != nil {
			fatal("%v", err)
		}
		if len(list) == 0 {
			fmt.Println("No paired devices. Run `paddock pair` to add one.")
			return
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tNAME\tPLATFORM\tPERM\tPAIRED\tLAST SEEN\tSTATE")
		for _, d := range list {
			seen := "never"
			if !d.LastSeen.IsZero() {
				seen = d.LastSeen.Local().Format("2006-01-02 15:04") + " via " + d.LastRoute
			}
			state := "active"
			if d.Revoked {
				state = "revoked " + d.RevokedAt.Local().Format("2006-01-02")
			}
			if d.Push != nil && !d.Revoked {
				state += ", push"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", d.ID, d.Name, d.Platform, d.Perm, d.PairedAt.Local().Format("2006-01-02"), seen, state)
		}
		tw.Flush()
		return
	}
	need := func(n int, usage string) {
		if len(args) < n {
			fatal("usage: paddock devices %s", usage)
		}
	}
	var err error
	switch args[0] {
	case "revoke":
		need(2, "revoke ID")
		err = reg.Revoke(args[1])
		if err == nil {
			fmt.Println("revoked; its sessions close within a few seconds if a hub is running")
		}
	case "rm", "remove":
		need(2, "rm ID")
		err = reg.Remove(args[1])
	case "perm":
		need(3, "perm ID view|approve|full")
		var p pairing.Perm
		if p, err = pairing.ParsePerm(args[2]); err == nil {
			err = reg.SetPerm(args[1], p)
		}
	case "rename":
		need(3, "rename ID NAME")
		err = reg.Rename(args[1], strings.Join(args[2:], " "))
	default:
		fatal("usage: paddock devices [list | revoke ID | rm ID | perm ID LEVEL | rename ID NAME]")
	}
	if err != nil {
		fatal("%v", err)
	}
}

func routes(via string) []relay.Route {
	switch via {
	case "":
		return nil
	case "lan", "direct", "private", "relay":
		return []relay.Route{relay.Route(via)}
	}
	fatal("--via must be lan, direct, private or relay")
	return nil
}

func runJoin(cfg *config.Config, log *slog.Logger, args []string) {
	fs := flag.NewFlagSet("join", flag.ExitOnError)
	host, _ := os.Hostname()
	name := fs.String("name", host, "this device's name, as the hub shows it")
	platform := fs.String("platform", runtime.GOOS, "platform label")
	via := fs.String("via", "", "only try this route: lan | direct | relay")
	_ = fs.Parse(args)
	if fs.NArg() != 1 {
		fatal("usage: paddock join [--name N] 'paddock://pair?o=…'")
	}
	home := config.Home()
	dev, err := pairing.LoadOrCreateDevice(home)
	if err != nil {
		fatal("%v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	rec, err := remote.Pair(ctx, remote.PairOptions{Device: dev, Offer: fs.Arg(0), Name: *name, Platform: *platform,
		Store: pairing.OpenHubs(home), Only: routes(*via)})
	if err != nil {
		fatal("%v", err)
	}
	fmt.Printf("paired with %s as %s (%s)\n", rec.Name, rec.DeviceID, rec.Perm)
}

func runRemote(cfg *config.Config, log *slog.Logger, args []string) {
	fs := flag.NewFlagSet("remote", flag.ExitOnError)
	hubID := fs.String("hub", "", "hub ID or name (default: the most recent)")
	via := fs.String("via", "", "only try this route: lan | direct | relay")
	method := fs.String("X", "GET", "HTTP method")
	data := fs.String("d", "", "request body (JSON)")
	_ = fs.Parse(args)
	home := config.Home()
	store := pairing.OpenHubs(home)
	if fs.NArg() == 1 && fs.Arg(0) == "hubs" {
		list, err := store.List()
		if err != nil {
			fatal("%v", err)
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "NAME\tID\tPERM\tRELAY\tADDRESSES")
		for _, h := range list {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", h.Name, h.ID, h.Perm, h.Relay, strings.Join(h.Addrs, " "))
		}
		tw.Flush()
		return
	}
	if fs.NArg() != 1 {
		fatal("usage: paddock remote [--hub ID] [--via lan|relay] [-X METHOD] [-d JSON] URL | ping | hubs\n  e.g. paddock remote http://agentd/v1/sessions")
	}
	rec, err := store.Get(*hubID)
	if err != nil {
		fatal("no paired hub (run `paddock join`): %v", err)
	}
	dev, err := pairing.LoadOrCreateDevice(home)
	if err != nil {
		fatal("%v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	c, err := remote.Connect(ctx, remote.ClientOptions{Device: dev, Hub: *rec, Store: store, Only: routes(*via)})
	if err != nil {
		fatal("%v", err)
	}
	defer c.Close()
	fmt.Fprintf(os.Stderr, "connected to %s via %s (%s)\n", rec.Name, c.Route(), c.Perm())
	target := fs.Arg(0)
	if target == "ping" {
		d, err := c.Ping(ctx)
		if err != nil {
			fatal("%v", err)
		}
		fmt.Printf("pong in %s\n", d.Round(time.Microsecond))
		return
	}
	if !strings.Contains(target, "://") {
		target = "http://" + strings.TrimPrefix(target, "/")
	}
	var body io.Reader
	if *data != "" {
		body = strings.NewReader(*data)
	}
	req, err := http.NewRequestWithContext(ctx, *method, target, body)
	if err != nil {
		fatal("%v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTPClient().Do(req)
	if err != nil {
		fatal("%v", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(os.Stdout, resp.Body)
	if resp.StatusCode/100 != 2 {
		fatal("%s", resp.Status)
	}
}
