package main

// paddock devices: phones and laptops paired with this Hub, and the
// machines that run its agents (node.go).
//
// Settings for the Hub live in remote.json under the Paddock home:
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
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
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

const devicesUsage = `paddock devices: pair phones and laptops; add machines that run agents

Usage:
  paddock devices [--json]                       phones, laptops and machines
  paddock devices pair [--perm view|approve|full] [--name N] [--ttl 10m] [--json] [--no-wait]
  paddock devices pair --remote [--hub ID]       from a machine paired with a Hub (full permission there)
  paddock devices phones [list] [--json]
  paddock devices phones revoke|remove ID
  paddock devices phones perm ID view|approve|full
  paddock devices phones rename ID NAME
  paddock devices machines [list] [--json] [--api ADDR]
  paddock devices machines show NAME [--json]
  paddock devices machines add ssh HOST [--name N] [--trust FINGERPRINT] [--yes]
  paddock devices machines invite [NAME]         a one-time code for a machine that dials in
  paddock devices machines remove NAME [--stop]
  paddock devices machines logs NAME [-n LINES]
  paddock devices machines reconnect NAME

devices pair shows a QR code (and a link) for a phone or laptop to pair with
the Hub running here, and waits for it. It needs a running Hub: paddock hub
start, or the Paddock app. On the machine you add, "paddock hub join" uses
the invite code. machines commands talk to the Hub's agent service
(--api ADDR, default PADDOCK_AGENTD or 127.0.0.1:3536).`

func init() {
	register(&command{name: "devices", group: groupHub, usage: devicesUsage,
		summary: "pair phones and laptops; add machines that run agents", run: runDevicesCmd})
}

func runDevicesCmd(cfg *config.Config, log *slog.Logger, args []string) {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		devicesOverview(args)
		return
	}
	switch args[0] {
	case "pair":
		runPair(cfg, log, args[1:])
	case "phones":
		runPhones(args[1:])
	case "machines":
		runMachines(args[1:])
	default:
		unknownSub("devices", args[0])
	}
}

// devicesOverview lists the paired devices and, when the Hub's agent
// service answers, its machines.
func devicesOverview(args []string) {
	_, flags := parseArgs(args, nil, "json")
	phones := pairedDevices()
	var machines []nodes.Status
	c := &hubClient{base: agentdURL()}
	machinesErr := c.do("GET", "/v1/nodes", nil, &machines)
	if has(flags, "json") {
		out := map[string]any{"phones": phones, "machines": machines}
		if machinesErr != nil {
			out["machines"] = nil
		}
		printJSON(out)
		return
	}
	fmt.Println("Phones and laptops:")
	if len(phones) == 0 {
		fmt.Println("  none. paddock devices pair adds one.")
	} else {
		fmt.Print(devicesTable(phones))
	}
	fmt.Println("\nMachines:")
	switch {
	case machinesErr != nil:
		fmt.Println("  the Hub's agent service is not answering here; paddock hub start runs it.")
	case len(machines) == 0:
		fmt.Println("  only this one. paddock devices machines add adds one.")
	default:
		fmt.Print(machinesTable(machines))
	}
}

// pairedDevices are the devices in this home's registry (none when there
// is no registry yet: reading creates nothing).
func pairedDevices() []pairing.PairedDevice {
	reg := pairing.OpenRegistry(config.Home())
	if !fileExists(reg.Path()) {
		return []pairing.PairedDevice{}
	}
	list, err := reg.Devices()
	if err != nil {
		fatal("%v", err)
	}
	return list
}

func runPair(cfg *config.Config, log *slog.Logger, args []string) {
	st := loadRemoteSettings()
	fs := flag.NewFlagSet("pair", flag.ExitOnError)
	permS := fs.String("perm", "approve", "what the device may do: view | approve | full")
	name := fs.String("name", "", "suggested device name")
	ttl := fs.Duration("ttl", 10*time.Minute, "how long the code stays valid")
	relayURL := fs.String("relay", st.Relay, "relay base URL")
	listen := fs.String("listen", st.Listen, "the Hub's LAN address")
	asJSON := fs.Bool("json", false, "print the offer as JSON and exit")
	noWait := fs.Bool("no-wait", false, "print the code and exit")
	viaHub := fs.Bool("remote", false, "ask the Hub this machine is paired with (paddock hub connect) for the code: the device joins that Hub's network (needs full permission there)")
	hubID := fs.String("hub", "", "with --remote: which joined Hub, by ID or name (default: the most recent)")
	_ = fs.Parse(args)
	if fs.NArg() > 0 {
		usageFail("paddock devices pair [--perm view|approve|full] [--name N] [--json] [--no-wait]")
	}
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
	port := hubserve.ListenPort(*listen)
	holder, busy := hubserve.LockInfo{}, false
	if fileExists(filepath.Join(home, "hub.lock")) {
		holder, busy = hubserve.Holder(home)
	}
	hubUp := busy || hubserve.Listening(port)
	if !hubUp && !*asJSON && !*noWait {
		fatal("no Hub is running here to complete the pairing: start one with `paddock hub start` (or open the Paddock app), then run this again")
	}
	hub, err := pairing.LoadOrCreateHub(home)
	if err != nil {
		fatal("%v", err)
	}
	reg := pairing.OpenRegistry(home)
	off, err := reg.CreateOffer(hub, pairing.OfferOptions{TTL: *ttl, Perm: perm, Name: *name, Addrs: hubserve.Addrs(*listen, port), Relay: *relayURL})
	if err != nil {
		fatal("%v", err)
	}
	if *asJSON {
		out, _ := json.Marshal(map[string]any{"url": off.URL(), "short": off.ShortURL(relay.DefaultURL), "offer": off.ID, "expires": off.Expires})
		fmt.Println(string(out))
		if !hubUp {
			fmt.Fprintln(os.Stderr, "paddock: no Hub is running here yet; the code works once one runs (paddock hub start)")
		}
		return
	}
	printQR(os.Stdout, off.URL())
	fmt.Printf("\nScan with the Paddock app, or on another machine run:\n  paddock hub connect '%s'\n\n", off.URL())
	fmt.Printf("Permission: %s · valid until %s · hub %s\n", perm, time.Unix(off.Expires, 0).Format("15:04"), hub.Name)
	if len(off.Addrs) > 0 {
		fmt.Printf("Direct: %s\n", strings.Join(off.Addrs, ", "))
	}
	if off.Relay != "" {
		fmt.Printf("Relay:  %s\n", off.Relay)
	} else {
		fmt.Println("Relay:  none (same network or private network only; remote.json or --relay turned it off)")
	}
	if !hubUp {
		fmt.Println("\nNo Hub is running here yet; the code works once one runs (paddock hub start).")
	}
	if *noWait {
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithDeadline(ctx, time.Unix(off.Expires, 0))
	defer cancel()
	if busy {
		fmt.Printf("\nThe Hub runs in %s; it completes the pairing.\n", ownerName(holder))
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
		fatal("not paired with a Hub (run `paddock hub connect` first): %v", err)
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
	fmt.Printf("\nThe device pairs with %s, the Hub of this network. Scan with the Paddock app, or on another machine run:\n  paddock hub connect '%s'\n\n", rec.Name, rep.URL)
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

func runPhones(args []string) {
	pos, flags := parseArgs(args, nil, "json")
	if len(pos) == 0 || pos[0] == "list" || pos[0] == "ls" {
		list := pairedDevices()
		if has(flags, "json") {
			printJSON(list)
			return
		}
		if len(list) == 0 {
			fmt.Println("No paired devices. Run `paddock devices pair` to add one.")
			return
		}
		fmt.Print(devicesTable(list))
		return
	}
	reg := pairing.OpenRegistry(config.Home())
	need := func(n int, usage string) {
		if len(pos) < n {
			usageFail("paddock devices phones %s", usage)
		}
	}
	var err error
	switch pos[0] {
	case "revoke":
		need(2, "revoke ID")
		err = reg.Revoke(pos[1])
		if err == nil {
			fmt.Println("revoked; its sessions close within a few seconds if a hub is running")
		}
	case "remove", "rm", "delete":
		need(2, "remove ID")
		err = reg.Remove(pos[1])
	case "perm":
		need(3, "perm ID view|approve|full")
		var p pairing.Perm
		if p, err = pairing.ParsePerm(pos[2]); err == nil {
			err = reg.SetPerm(pos[1], p)
		}
	case "rename":
		need(3, "rename ID NAME")
		err = reg.Rename(pos[1], strings.Join(pos[2:], " "))
	default:
		unknownSub("devices phones", pos[0])
	}
	if err != nil {
		fatal("%v", err)
	}
}
