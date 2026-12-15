package main

// Machines that run a Hub's agents (docs/DISTRIBUTED.md): paddock
// devices machines …, and on the machine itself paddock hub join. All but
// join talk to the Hub's agent service (--api ADDR, default PADDOCK_AGENTD
// or 127.0.0.1:3536).

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"golang.org/x/term"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/config"
	"paddock/internal/nodes"
	"paddock/internal/signinimport"
)

// runNodeAgentd serves agentd as a node: no team layer (the Hub has it);
// the agents' gateway is gwListen, forwarded to the Hub.
func runNodeAgentd(log *slog.Logger, listen, gwListen string) {
	home := config.Home()
	gw, err := net.Listen("tcp", gwListen)
	if err != nil {
		log.Warn("gateway address busy, using another port", "addr", gwListen, "err", err)
		if gw, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			fatal("%v", err)
		}
	}
	m, err := agentd.New(agentd.Options{Home: home, Gateway: "http://" + gw.Addr().String(), Log: log})
	if err != nil {
		fatal("agentd: %v", err)
	}
	n := nodes.NewNode(m, gw, nodes.NodeOptions{Home: home, API: listen, Log: log, SignIns: signinimport.Recent, Release: version})
	srv := &http.Server{Addr: listen, Handler: m.Handler(), ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if jc, ok := nodes.LoadJoin(home); ok {
		log.Info("dial-in node", "hub", jc.Hub, "name", jc.Name)
		go n.RunDialIn(ctx, jc)
	}
	go func() {
		select {
		case <-ctx.Done():
		case <-n.Done():
			log.Info("shutdown requested by the hub")
		}
		sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	log.Info("node agentd listening", "addr", "http://"+listen, "gateway", gw.Addr().String(), "home", home, "version", nodes.SelfVersion())
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		m.Close()
		fatal("%v", err)
	}
	m.Close()
	gw.Close()
}

// detachAgentd restarts `paddock hub start --only agents` (without
// --detach) in the background and waits until it serves.
func detachAgentd(args []string, listen string) {
	var rest []string
	for _, a := range args {
		if a != "--detach" && a != "-detach" && a != "--detach=true" {
			rest = append(rest, a)
		}
	}
	pid, err := nodes.Detach(config.Home(), append([]string{"hub", "start", "--only", "agents"}, rest...), listen)
	if err != nil {
		fatal("%v", err)
	}
	fmt.Printf("the agent service runs in the background (pid %d), log in %s\n", pid, config.Home())
}

func runMachines(args []string) {
	pos, flags := parseArgs(args, []string{"name", "trust", "api", "n", "lines"}, "json", "yes", "stop")
	api := agentdURL()
	if a := flags["api"]; a != "" {
		api = "http://" + strings.TrimPrefix(a, "http://")
	}
	c := &hubClient{base: api}
	need := func(n int, usage string) {
		if len(pos) < n {
			usageFail("paddock devices machines %s", usage)
		}
	}
	if len(pos) == 0 {
		pos = []string{"list"}
	}
	switch pos[0] {
	case "add":
		need(2, "add ssh HOST [--name N] | add dial-in [NAME]")
		switch pos[1] {
		case "ssh":
			need(3, "add ssh HOST [--name N] [--trust FINGERPRINT] [--yes]")
			nodeAddSSH(c, pos[2], flags["name"], flags["trust"], has(flags, "yes"))
		case "dial-in", "dialin", "join":
			nodeInvite(c, strings.Join(pos[2:], " "))
		default:
			usageFail("machine kinds: ssh, dial-in")
		}
	case "invite":
		nodeInvite(c, firstArg(pos[1:], flags["name"]))
	case "list", "ls":
		var list []nodes.Status
		if err := c.do("GET", "/v1/nodes", nil, &list); err != nil {
			fatal("%v", err)
		}
		if has(flags, "json") {
			if list == nil {
				list = []nodes.Status{}
			}
			printJSON(list)
			return
		}
		fmt.Print(machinesTable(list))
	case "show", "status":
		need(2, "show NAME [--json]")
		var st nodes.Status
		if err := c.do("GET", "/v1/nodes/"+pos[1], nil, &st); err != nil {
			fatal("%v", err)
		}
		printJSON(st)
	case "remove", "rm", "delete":
		need(2, "remove NAME [--stop]")
		q := ""
		if has(flags, "stop") {
			q = "?stop=1"
		}
		if err := c.do("DELETE", "/v1/nodes/"+pos[1]+q, nil, nil); err != nil {
			fatal("%v", err)
		}
		fmt.Printf("removed %s\n", pos[1])
	case "logs", "log":
		need(2, "logs NAME [-n LINES]")
		n := firstArg(nil, flags["n"], flags["lines"], "200")
		b, err := c.raw("GET", "/v1/nodes/"+pos[1]+"/logs?lines="+n)
		if err != nil {
			fatal("%v", err)
		}
		os.Stdout.Write(b)
	case "reconnect":
		need(2, "reconnect NAME")
		if err := c.do("POST", "/v1/nodes/"+pos[1]+"/reconnect", struct{}{}, nil); err != nil {
			fatal("%v", err)
		}
	default:
		unknownSub("devices machines", pos[0])
	}
}

// machinesTable lists the machines and their state.
func machinesTable(list []nodes.Status) string {
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tKIND\tSTATUS\tPLATFORM\tVERSION\tLOAD\tSESSIONS\tAGENTS\tHOST")
	for _, s := range list {
		plat, ver, load, sess, agents := "-", "-", "-", "-", "-"
		if i := s.Info; i != nil {
			plat, ver = i.OS+"/"+i.Arch, i.Version
			load = fmt.Sprintf("%.2f/%d", i.Load, i.CPUs)
			sess = strconv.Itoa(i.Sessions)
			var ids []string
			for _, a := range i.Agents {
				if a.Installed && a.ACP {
					ids = append(ids, a.ID)
				}
			}
			agents = strings.Join(ids, ",")
		}
		st := s.Status
		if s.Outdated {
			st += " (outdated)"
		}
		if s.Error != "" && s.Status != nodes.StatusOnline {
			st += ": " + firstLineOf(s.Error, 50)
		}
		host := s.Host
		if host == "" {
			host = s.Fingerprint
			if len(host) > 12 {
				host = "cert " + host[:12]
			}
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", s.Name, s.Kind, st, plat, ver, load, sess, agents, host)
	}
	_ = w.Flush()
	return b.String()
}

func nodeAddSSH(c *hubClient, host, name, trust string, yes bool) {
	password := ""
	for {
		var st nodes.Status
		err := c.do("POST", "/v1/nodes", nodes.AddRequest{Kind: nodes.KindSSH, Host: host, Name: name, Trust: trust, Password: password}, &st)
		if he, ok := err.(*hubError); ok && he.NeedsPassword {
			if he.Refused {
				fmt.Println("Wrong password.")
			} else {
				fmt.Printf("%s accepted none of your ssh keys. Its password is used once to install\nPaddock's own key there and is not saved.\n", host)
			}
			fmt.Printf("Password for %s: ", host)
			b, rerr := term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Println()
			if rerr != nil || len(b) == 0 {
				fatal("not added")
			}
			password = string(b)
			continue
		}
		if he, ok := err.(*hubError); ok && he.Fingerprint != "" && trust == "" {
			fmt.Printf("The host key of %s is not in known_hosts.\nIts fingerprint is %s.\n", he.Host, he.Fingerprint)
			if !yes {
				fmt.Print("Trust it and add it to ~/.ssh/known_hosts? [y/N] ")
				line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
				if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), "y") {
					fatal("not added")
				}
			}
			trust = he.Fingerprint
			continue
		}
		if err != nil {
			fatal("%v", err)
		}
		fmt.Printf("added %s (%s): %s", st.Name, st.Host, st.Status)
		if st.Info != nil {
			fmt.Printf(", %s/%s, agentd %s", st.Info.OS, st.Info.Arch, st.Info.Version)
		}
		if st.Error != "" {
			fmt.Printf(" (%s)", st.Error)
		}
		fmt.Println()
		return
	}
}

func nodeInvite(c *hubClient, name string) {
	var res struct {
		Code        string `json:"code"`
		Expires     string `json:"expires"`
		Fingerprint string `json:"fingerprint"`
		Listen      string `json:"listen"`
	}
	if err := c.do("POST", "/v1/nodes/invite", map[string]string{"name": name}, &res); err != nil {
		fatal("%v", err)
	}
	fmt.Printf("code %s (one use, expires %s)\n", res.Code, res.Expires)
	if res.Listen == "" {
		fmt.Println("note: this Hub does not take machines that dial in; restart it with --nodes-listen :" + nodes.DefaultHubPort)
	}
	fmt.Printf("on the machine to add, run:\n  paddock hub join <this machine's address>[:%s] %s\n", nodes.DefaultHubPort, res.Code)
}

func firstArg(pos []string, more ...string) string {
	if len(pos) > 0 {
		return pos[0]
	}
	for _, m := range more {
		if m != "" {
			return m
		}
	}
	return ""
}

func firstLineOf(s string, max int) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > max {
		s = s[:max] + "…"
	}
	return s
}

// hubClient calls the Hub's agentd API.
type hubClient struct{ base string }

type hubError struct {
	Message     string `json:"error"`
	Host        string `json:"host"`
	Fingerprint string `json:"fingerprint"`
	// NeedsPassword: the host refused every key; Refused: and the
	// password given.
	NeedsPassword bool `json:"needs_password"`
	Refused       bool `json:"password_refused"`
}

func (e *hubError) Error() string { return e.Message }

func (c *hubClient) send(method, path string, body any) (*http.Response, error) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+path, rd)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("the Hub's agent service is not running at %s (start it with `paddock hub start`): %w", c.base, err)
	}
	if res.StatusCode >= 300 {
		defer res.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		var he hubError
		if json.Unmarshal(b, &he) == nil && he.Message != "" {
			return nil, &he
		}
		return nil, fmt.Errorf("%s: %s", res.Status, strings.TrimSpace(string(b)))
	}
	return res, nil
}

func (c *hubClient) do(method, path string, body, out any) error {
	res, err := c.send(method, path, body)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if out != nil {
		return json.NewDecoder(res.Body).Decode(out)
	}
	return nil
}

func (c *hubClient) raw(method, path string) ([]byte, error) {
	res, err := c.send(method, path, nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	return io.ReadAll(res.Body)
}
