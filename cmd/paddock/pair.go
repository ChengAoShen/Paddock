package main

// Remote access commands:
//
//	paddock hub [--listen :3537] [--relay URL]   serve paired devices (LAN + relay)
//	paddock pair [--perm approve] [--name N]     show a pairing QR code and wait
//	paddock pair --remote [--hub ID]             the same, from a machine that joined a Hub (full permission)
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
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"rsc.io/qr"

	"paddock/internal/config"
	"paddock/internal/hubserve"
	"paddock/internal/nodes"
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

func loadRemoteSettings() hubserve.Settings {
	s, err := hubserve.LoadSettings(config.Home())
	if err != nil {
		fatal("%v", err)
	}
	return s
}

func runHub(cfg *config.Config, log *slog.Logger, args []string) {
	st := loadRemoteSettings()
	fs := flag.NewFlagSet("hub", flag.ExitOnError)
	listen := fs.String("listen", st.Listen, "LAN/private-network address for devices")
	relayURL := fs.String("relay", st.Relay, "relay base URL (wss://…); empty or off disables the relay")
	agentdAt := fs.String("agentd", agentdAddr(), "agentd address to serve to devices (default PADDOCK_AGENTD or 127.0.0.1:3536)")
	noMDNS := fs.Bool("no-mdns", false, "do not advertise on the local network")
	_ = fs.Parse(args)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ready := make(chan struct{})
	go func() {
		<-ready
		recordService(log, "hub", net.JoinHostPort("127.0.0.1", strconv.Itoa(hubserve.ListenPort(*listen))))
	}()
	err := hubserve.Serve(ctx, hubserve.Options{Home: config.Home(), Listen: *listen, Relay: hubserve.RelayFlag(*relayURL),
		Agentd: *agentdAt, Gateway: cfg.Listen, MDNS: !*noMDNS, Owner: "paddock hub", Log: log,
		Self:    remote.HubSelf{Release: nodes.ReleaseName(version), Build: "cli"},
		Updater: hubUpdater{cliUpdater(log)}}, ready)
	var busy *hubserve.BusyError
	if errors.As(err, &busy) {
		fatal("%v: it serves paired devices already (pairing, devices and pushes work through it); quit it first to run the Hub here", busy)
	}
	if err != nil && ctx.Err() == nil {
		fatal("hub: %v", err)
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
	viaHub := fs.Bool("remote", false, "ask the Hub this machine joined (paddock join) for the code: the device joins that Hub's network (needs full permission there)")
	hubID := fs.String("hub", "", "with --remote: which joined Hub, by ID or name (default: the most recent)")
	_ = fs.Parse(args)
	if *viaHub {
		perm, err := pairing.ParsePerm(*permS)
		if err != nil {
			fatal("%v", err)
		}
		pairThroughHub(*hubID, perm, *name, *asJSON, *noWait)
		return
	}
	*relayURL = hubserve.RelayFlag(*relayURL)
	perm, err := pairing.ParsePerm(*permS)
	if err != nil {
		fatal("%v", err)
	}
	home := config.Home()
	hub, err := pairing.LoadOrCreateHub(home)
	if err != nil {
		fatal("%v", err)
	}
	port := hubserve.ListenPort(*listen)
	reg := pairing.OpenRegistry(home)
	off, err := reg.CreateOffer(hub, pairing.OfferOptions{TTL: *ttl, Perm: perm, Name: *name, Addrs: hubserve.Addrs(*listen, port), Relay: *relayURL})
	if err != nil {
		fatal("%v", err)
	}
	if *asJSON {
		out, _ := json.Marshal(map[string]any{"url": off.URL(), "short": off.ShortURL(relay.DefaultURL), "offer": off.ID, "expires": off.Expires})
		fmt.Println(string(out))
		return
	}
	printQR(os.Stdout, off.URL())
	fmt.Printf("\nScan with the Paddock app, or on another machine run:\n  paddock join '%s'\n\n", off.URL())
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
	if holder, busy := hubserve.Holder(home); busy {
		fmt.Printf("\nThe Hub runs in %s; it completes the pairing.\n", ownerName(holder))
	} else if !hubserve.Listening(port) {
		fmt.Println("\nNo hub is running here; serving until paired (run `paddock hub` to keep serving).")
		quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
		h, err := hubserve.Start(ctx, hubserve.Options{Home: home, Listen: *listen, Relay: *relayURL,
			Gateway: cfg.Listen, MDNS: true, Owner: "paddock pair", Log: quiet})
		if err != nil {
			fatal("hub: %v", err)
		}
		defer h.Close()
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

// pairThroughHub asks a Hub this machine joined for a pairing offer, as
// a device with full permission there may: the new device pairs with
// that Hub, by its own routes, and is listed there as paired from here.
func pairThroughHub(hubID string, perm pairing.Perm, name string, asJSON, noWait bool) {
	home := config.Home()
	store := pairing.OpenHubs(home)
	rec, err := store.Get(hubID)
	if err != nil {
		fatal("no joined Hub (run `paddock join` first): %v", err)
	}
	dev, err := pairing.LoadOrCreateDevice(home)
	if err != nil {
		fatal("%v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	c, err := remote.Connect(ctx, remote.ClientOptions{Device: dev, Hub: *rec, Store: store})
	if err != nil {
		cancel()
		fatal("%v", err)
	}
	defer c.Close()
	// The devices before, to tell the new one (or one paired again) by.
	before := map[string]time.Time{}
	if list, err := c.Devices(ctx); err == nil {
		for _, d := range list {
			before[d.ID] = d.PairedAt
		}
	}
	rep, err := c.CreateOffer(ctx, perm, name)
	cancel()
	var se *remote.StatusError
	if errors.As(err, &se) && se.Code == http.StatusForbidden {
		fatal("pairing a device needs full permission on %s; this machine has %s", rec.Name, c.Perm())
	}
	if err != nil {
		fatal("%v", err)
	}
	if asJSON {
		out, _ := json.Marshal(map[string]any{"url": rep.URL, "short": rep.Short, "offer": rep.ID, "expires": rep.Expires, "hub": rec.Name})
		fmt.Println(string(out))
		return
	}
	printQR(os.Stdout, rep.URL)
	fmt.Printf("\nThe device pairs with %s, the Hub of this network. Scan with the Paddock app, or on another machine run:\n  paddock join '%s'\n\n", rec.Name, rep.URL)
	fmt.Printf("Permission: %s · valid until %s\n", rep.Perm, time.Unix(rep.Expires, 0).Format("15:04"))
	if rep.Relay == "" {
		fmt.Println("Relay:  none (the Hub's relay is off: same network or private network only)")
	}
	if noWait {
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel = context.WithDeadline(ctx, time.Unix(rep.Expires, 0))
	defer cancel()
	fmt.Print("Waiting for the device… ")
	for {
		select {
		case <-ctx.Done():
			fmt.Println("the code expired.")
			os.Exit(1)
		case <-time.After(time.Second):
		}
		list, err := c.Devices(ctx)
		if err != nil {
			continue
		}
		for _, d := range list {
			if at, ok := before[d.ID]; d.PairedBy == dev.ID() && (!ok || !at.Equal(d.PairedAt)) {
				fmt.Printf("paired: %s (%s, %s)\n", d.Name, d.ID, d.Perm)
				return
			}
		}
	}
}

func ownerName(i hubserve.LockInfo) string {
	if i.Owner == "" {
		return "another process"
	}
	if i.PID > 0 {
		return fmt.Sprintf("%s (pid %d)", i.Owner, i.PID)
	}
	return i.Owner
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

// devicesTable lists the paired devices, with who paired each one: the
// name of the device whose offer it used, "-" when it was paired at this
// computer.
func devicesTable(list []pairing.PairedDevice) string {
	names := map[string]string{}
	for _, d := range list {
		names[d.ID] = d.Name
	}
	var b strings.Builder
	tw := tabwriter.NewWriter(&b, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tNAME\tPLATFORM\tPERM\tPAIRED\tPAIRED BY\tLAST SEEN\tSTATE")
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
		by := "-"
		if d.PairedBy != "" {
			by = firstNonEmptyStr(names[d.PairedBy], d.PairedBy)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", d.ID, d.Name, d.Platform, d.Perm, d.PairedAt.Local().Format("2006-01-02"), by, seen, state)
	}
	tw.Flush()
	return b.String()
}

func firstNonEmptyStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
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
		fmt.Print(devicesTable(list))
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
