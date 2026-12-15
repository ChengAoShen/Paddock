package main

// paddock hub: this machine's Hub (the model gateway, the agent service
// and the Hub that serves paired devices), and the Hubs it joined.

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
	"path/filepath"
	"runtime"
	"strings"
	"text/tabwriter"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/config"
	"paddock/internal/hubserve"
	"paddock/internal/localhost"
	"paddock/internal/nodes"
	"paddock/internal/pairing"
	"paddock/internal/relay"
	"paddock/internal/remote"
	"paddock/internal/selfupdate"
)

const hubUsage = `paddock hub: run this machine's Hub, or connect this machine to another Hub

Usage:
  paddock hub start [--only gateway|agents|devices] [--force] [FLAGS]
  paddock hub stop
  paddock hub status [--json]
  paddock hub join HUB[:PORT] CODE [--name N] [--detach]
  paddock hub connect 'paddock://pair?o=…' [--name N] [--platform P] [--via lan|direct|relay]
  paddock hub hubs [--json]

hub start runs the whole Hub in this process: the model gateway (:3535), the
agent service (:3536, machines dial in on :3538) and the Hub that serves paired
devices (:3537). A part that already serves is used as it is. It refuses when
the Paddock app or another Hub already runs on this data folder; --force starts
anyway. It prints the data folder and the ports, and serves until Ctrl-C or
paddock hub stop.
  --only gateway                   the model gateway alone
  --only agents                    the agent service alone
      --listen ADDR                its address (default 127.0.0.1:3536)
      --nodes-listen ADDR|off      where machines dial in (default :3538)
      --detach                     run in the background and return
  --only devices                   the Hub for paired devices alone
  with no --only, or --only devices:
      --listen ADDR                LAN address for devices (default :3537, remote.json)
      --relay URL|off              relay for devices away from the LAN (remote.json)
      --agentd ADDR                the agent service to serve (default 127.0.0.1:3536)
      --nodes-listen ADDR|off      where machines dial in (default :3538)
      --no-mdns                    do not advertise on the local network
"paddock hub --all" is the old spelling of "paddock hub start" and still works.

hub stop stops the Hub services started from this command line (not the app's).
hub status says who runs the Hub on this data folder, and what serves on its ports.
hub join, on a machine you add: join a Hub with the code from
  "paddock devices machines invite" on the Hub, then run its agents for it.
hub connect pairs this machine with a Hub as a device (the link from
  "paddock devices pair" on the Hub). hub hubs lists the Hubs it is paired with.`

func init() {
	register(&command{name: "hub", group: groupHub, usage: hubUsage,
		summary: "start, stop and check this machine's Hub; join or connect to another", run: runHubCmd})
}

func runHubCmd(cfg *config.Config, log *slog.Logger, args []string) {
	if len(args) == 0 {
		fmt.Println(hubUsage)
		exit(2)
	}
	switch args[0] {
	case "start":
		hubStart(cfg, log, args[1:])
	case "stop":
		hubStop(args[1:])
	case "status":
		hubStatusCmd(cfg, args[1:])
	case "join":
		hubJoin(cfg, log, args[1:])
	case "connect":
		hubConnect(args[1:])
	case "hubs":
		hubHubs(args[1:])
	case "call":
		hubCall(args[1:])
	default:
		unknownSub("hub", args[0])
	}
}

// runServices runs the services o asks for in this process (services.go);
// tests replace it.
var runServices = serveParts

func loadRemoteSettings() hubserve.Settings {
	s, err := hubserve.LoadSettings(config.Home())
	if err != nil {
		fatal("%v", err)
	}
	return s
}

// takeOnly pulls --only PART and --force out of hub start's arguments.
func takeOnly(args []string) (only string, force bool, rest []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--only" || a == "-only":
			if i+1 >= len(args) {
				usageFail("--only wants gateway, agents or devices")
			}
			only = args[i+1]
			i++
		case strings.HasPrefix(a, "--only=") || strings.HasPrefix(a, "-only="):
			only = a[strings.Index(a, "=")+1:]
		case a == "--force" || a == "-force" || a == "--force=true":
			force = true
		default:
			rest = append(rest, a)
		}
	}
	return only, force, rest
}

func hubStart(cfg *config.Config, log *slog.Logger, args []string) {
	only, force, rest := takeOnly(args)
	var parts localhost.Part
	switch only {
	case "", "all":
		parts = localhost.All
	case "gateway":
		parts = localhost.Gateway
	case "agents", "agentd":
		parts = localhost.Agentd
	case "devices", "hub":
		parts = localhost.Hub
	default:
		usageFail("--only wants gateway, agents or devices, not %q", only)
	}
	switch parts {
	case localhost.Gateway:
		if len(rest) > 0 && !fromServiceAlias {
			usageFail("hub start --only gateway takes no other flags (its address is gateway.json's listen)")
		}
		startParts(log, force, localhost.Options{Parts: localhost.Gateway})
	case localhost.Agentd:
		startAgents(log, force, rest)
	default:
		startHub(log, force, parts, rest)
	}
}

// startAgents is hub start --only agents (and agentd's old flags, with
// --node and --gateway-listen for a machine of another Hub).
func startAgents(log *slog.Logger, force bool, args []string) {
	fs := flag.NewFlagSet("hub start --only agents", flag.ExitOnError)
	listen := fs.String("listen", agentd.DefaultListen, "address to serve on (keep it on loopback)")
	nodeMode := fs.Bool("node", false, "run as a machine of a Hub (no team layer; agents reach the Hub's gateway through --gateway-listen)")
	gwListen := fs.String("gateway-listen", fmt.Sprintf("127.0.0.1:%d", nodes.DefaultGatewayPort), "node: where agents see the Hub's gateway")
	nodesListen := fs.String("nodes-listen", "", "where machines dial in (default :"+nodes.DefaultHubPort+" when --listen is the default, else none; off: none)")
	detach := fs.Bool("detach", false, "start in the background (survives the terminal or SSH session) and return")
	_ = fs.Parse(args)
	if fs.NArg() > 0 {
		usageFail("hub start --only agents takes flags only, not %q", fs.Arg(0))
	}
	if *detach && os.Getenv(nodes.EnvDetached) == "" {
		if force || fromServiceAlias {
			args = append(args, "--force") // the one in the background checks nothing either
		}
		detachAgentd(args, *listen)
		return
	}
	if _, joined := nodes.LoadJoin(config.Home()); *nodeMode || joined {
		runNodeAgentd(log, *listen, *gwListen)
		return
	}
	startParts(log, force, localhost.Options{Parts: localhost.Agentd, Agentd: *listen, NodesListen: *nodesListen})
}

// startHub is hub start (the whole Hub) and hub start --only devices.
func startHub(log *slog.Logger, force bool, parts localhost.Part, args []string) {
	st := loadRemoteSettings()
	fs := flag.NewFlagSet("hub start", flag.ExitOnError)
	listen := fs.String("listen", st.Listen, "LAN/private-network address for devices")
	relayURL := fs.String("relay", st.Relay, "relay base URL (wss://…); empty or off disables the relay")
	agentdAt := fs.String("agentd", agentdAddr(), "agentd address (default PADDOCK_AGENTD or 127.0.0.1:3536)")
	noMDNS := fs.Bool("no-mdns", false, "do not advertise on the local network")
	nodesListen := fs.String("nodes-listen", "", "where machines dial in as nodes (default :"+nodes.DefaultHubPort+" when agentd is on its default address; off: none)")
	_ = fs.Parse(args)
	if fs.NArg() > 0 {
		usageFail("hub start takes flags only, not %q", fs.Arg(0))
	}
	startParts(log, force, localhost.Options{Parts: parts, Agentd: *agentdAt, NodesListen: *nodesListen,
		HubOptions: hubserve.Options{Listen: *listen, Relay: hubserve.RelayFlag(*relayURL),
			MDNS: !*noMDNS, Owner: "paddock hub", Log: log,
			Self:    remote.HubSelf{Release: nodes.ReleaseName(version), Build: "cli"},
			Updater: hubUpdater{cliUpdater(log)}}})
}

// startParts checks that no one else runs this Hub, says where it runs,
// and serves.
func startParts(log *slog.Logger, force bool, o localhost.Options) {
	home := config.Home()
	if !force && !fromServiceAlias {
		if who := hubOwner(home, serviceName(lastPart(o.Parts))); who != "" {
			fatal("%s already runs the Hub on %s; paddock hub status says more (--force starts anyway)", who, home)
		}
	}
	fmt.Printf("Paddock %s · data folder %s\n", version, home)
	runServices(log, o)
}

// lastPart is the part a process records itself under: the last of
// parts to start (services.go).
func lastPart(parts localhost.Part) localhost.Part {
	for _, p := range []localhost.Part{localhost.Hub, localhost.Agentd, localhost.Gateway} {
		if parts&p != 0 {
			return p
		}
	}
	return localhost.Gateway
}

// hubOwner is who already runs the Hub on home, "" for no one: the
// process holding hub.lock (the app, or a Hub), or a live service
// recorded under the same name as the one about to start.
func hubOwner(home, name string) string {
	if fileExists(filepath.Join(home, "hub.lock")) {
		if i, busy := hubserve.Holder(home); busy {
			return ownerName(i)
		}
	}
	for _, s := range selfupdate.Running(home) {
		if s.Name == name && s.PID != os.Getpid() {
			return fmt.Sprintf("paddock %s (pid %d)", strings.Join(s.Args, " "), s.PID)
		}
	}
	return ""
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

func hubStop(args []string) {
	_, _ = parseArgs(args, nil)
	home := config.Home()
	running := selfupdate.Running(home)
	if len(running) == 0 {
		if fileExists(filepath.Join(home, "hub.lock")) {
			if i, busy := hubserve.Holder(home); busy {
				fatal("%s runs the Hub here, not a paddock hub start: stop it there (quit the Paddock app)", ownerName(i))
			}
		}
		fmt.Println("No Hub service runs on", home)
		return
	}
	for i := len(running) - 1; i >= 0; i-- {
		s := running[i]
		selfupdate.Stop(s, 15*time.Second)
		fmt.Printf("stopped %s (pid %d, port %d)\n", s.Name, s.PID, s.Port)
	}
	if runtime.GOOS == "windows" {
		fmt.Println(`A "Paddock Hub" scheduled task starts its services again; end the task to keep them stopped.`)
	}
}

// hubState is what hub status says.
type hubState struct {
	Data     string             `json:"data"`
	Owner    *hubserve.LockInfo `json:"hub_owner,omitempty"` // who holds hub.lock
	Services []hubServiceState  `json:"services"`
	Ports    []hubPortState     `json:"ports"`
	Joined   string             `json:"joined_hub,omitempty"` // this machine is a node of that Hub
}

type hubServiceState struct {
	Name    string   `json:"name"`
	PID     int      `json:"pid"`
	Port    int      `json:"port"`
	Release string   `json:"release"`
	Args    []string `json:"args"`
	Started string   `json:"started"`
}

type hubPortState struct {
	Part    string `json:"part"`
	Addr    string `json:"addr"`
	Serving bool   `json:"serving"`
}

func hubStatusCmd(cfg *config.Config, args []string) {
	_, flags := parseArgs(args, nil, "json")
	home := config.Home()
	st := hubState{Data: home, Services: []hubServiceState{}}
	if fileExists(filepath.Join(home, "hub.lock")) {
		if i, busy := hubserve.Holder(home); busy {
			st.Owner = &i
		}
	}
	ports := map[string]string{}
	for _, s := range selfupdate.Running(home) {
		st.Services = append(st.Services, hubServiceState{s.Name, s.PID, s.Port, s.Release, s.Args, s.Started.Local().Format(time.RFC3339)})
		ports[s.Name] = fmt.Sprintf("127.0.0.1:%d", s.Port)
	}
	rs, _ := hubserve.LoadSettings(home)
	for _, p := range []struct{ part, name, addr string }{
		{"gateway", "gateway", cfg.Listen}, {"agents", "agentd", agentdAddr()}, {"devices", "hub", rs.Listen},
	} {
		addr := firstNonEmptyStr(ports[p.name], p.addr) // where a running service says it serves
		st.Ports = append(st.Ports, hubPortState{p.part, addr, dialable(addr)})
	}
	if j, ok := nodes.LoadJoin(home); ok {
		st.Joined = j.Hub
	}
	if has(flags, "json") {
		printJSON(st)
		return
	}
	fmt.Println("Data folder:", st.Data)
	switch {
	case st.Owner != nil:
		fmt.Println("Hub:        ", ownerName(*st.Owner))
	case len(st.Services) > 0:
		fmt.Println("Hub:         paddock hub start")
	default:
		fmt.Println("Hub:         not running here (paddock hub start, or open the Paddock app)")
	}
	if st.Joined != "" {
		fmt.Println("Machine of: ", st.Joined)
	}
	for _, s := range st.Services {
		fmt.Printf("  %-8s pid %-7d port %-6d %s  paddock %s\n", s.Name, s.PID, s.Port, s.Release, strings.Join(s.Args, " "))
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "PART\tADDRESS\tSERVING")
	for _, p := range st.Ports {
		fmt.Fprintf(tw, "%s\t%s\t%s\n", p.Part, p.Addr, yesNo(p.Serving))
	}
	tw.Flush()
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// dialable: something accepts connections at addr (":3537" is this
// machine's).
func dialable(addr string) bool {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	c, err := net.DialTimeout("tcp", net.JoinHostPort(host, port), 300*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// hubJoin joins a Hub as one of its machines, then serves its agents.
func hubJoin(cfg *config.Config, log *slog.Logger, args []string) {
	pos, flags := parseArgs(args, []string{"name"}, "detach")
	if len(pos) != 2 {
		usageFail("paddock hub join HUB[:PORT] CODE [--name N] [--detach]")
	}
	jc, err := nodes.Join(context.Background(), config.Home(), pos[0], pos[1], flags["name"])
	if err != nil {
		fatal("join: %v", err)
	}
	fmt.Printf("joined %s as %q (hub certificate %s…)\n", jc.Hub, jc.Name, jc.HubFingerprint[:16])
	fmt.Println("this machine now runs its agents for that Hub; keep this running (or use --detach)")
	agentArgs := []string{"--node"}
	if has(flags, "detach") {
		agentArgs = append(agentArgs, "--detach")
	}
	startAgents(log, true, agentArgs)
}

func routes(via string) []relay.Route {
	switch via {
	case "":
		return nil
	case "lan", "direct", "private", "relay":
		return []relay.Route{relay.Route(via)}
	}
	usageFail("--via must be lan, direct, private or relay")
	return nil
}

// hubConnect pairs this machine with a Hub, as a device.
func hubConnect(args []string) {
	fs := flag.NewFlagSet("hub connect", flag.ExitOnError)
	host, _ := os.Hostname()
	name := fs.String("name", host, "this device's name, as the Hub shows it")
	platform := fs.String("platform", runtime.GOOS, "platform label")
	via := fs.String("via", "", "only try this route: lan | direct | relay")
	_ = fs.Parse(args)
	if fs.NArg() != 1 {
		usageFail("paddock hub connect [--name N] 'paddock://pair?o=…'")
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

// hubHubs lists the Hubs this machine is paired with.
func hubHubs(args []string) {
	pos, flags := parseArgs(args, nil, "json")
	if len(pos) > 0 {
		usageFail("paddock hub hubs [--json]")
	}
	home := config.Home()
	list := []pairing.HubRecord{}
	if fileExists(filepath.Join(home, pairing.HubsFile)) {
		var err error
		if list, err = pairing.OpenHubs(home).List(); err != nil {
			fatal("%v", err)
		}
	}
	if has(flags, "json") {
		printJSON(list)
		return
	}
	if len(list) == 0 {
		fmt.Println("Not paired with any Hub. paddock hub connect LINK pairs this machine with one.")
		return
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tID\tPERM\tRELAY\tADDRESSES")
	for _, h := range list {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", h.Name, h.ID, h.Perm, h.Relay, strings.Join(h.Addrs, " "))
	}
	tw.Flush()
}

// hubCall calls a paired Hub's API (hidden; for debugging and tests).
func hubCall(args []string) {
	fs := flag.NewFlagSet("hub call", flag.ExitOnError)
	hubID := fs.String("hub", "", "hub ID or name (default: the most recent)")
	via := fs.String("via", "", "only try this route: lan | direct | relay")
	method := fs.String("X", "GET", "HTTP method")
	data := fs.String("d", "", "request body (JSON)")
	_ = fs.Parse(args)
	if fs.NArg() != 1 {
		usageFail("paddock hub call [--hub ID] [--via lan|relay] [-X METHOD] [-d JSON] URL | ping")
	}
	home := config.Home()
	store := pairing.OpenHubs(home)
	rec, err := store.Get(*hubID)
	if err != nil {
		fatal("no paired hub (run `paddock hub connect`): %v", err)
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

// printJSON writes v as indented JSON on stdout.
func printJSON(v any) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		fatal("%v", err)
	}
	fmt.Println(string(b))
}
