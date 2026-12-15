package nodes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// Making a machine reached over SSH the Hub (the desktop app's Devices ›
// Use this machine as the Hub…): this Hub puts the CLI there as it does
// for a node, starts the Hub's services there (gateway, agentd, hub: one
// `paddock hub --all` process, or three from a CLI older than 0.0.22) as
// that user's own Paddock (its own home, not the node's), and asks it
// for a pairing link, which the app then pairs with. Nothing moves: what
// is on this Hub stays here.

// HubStep is how one step of MakeHub goes.
type HubStep struct {
	Step   string `json:"step"`  // upload | start | pair
	State  string `json:"state"` // running | done | failed
	Detail string `json:"detail,omitempty"`
	Error  string `json:"error,omitempty"`
}

// HubSetup is what MakeHub made.
type HubSetup struct {
	// Link is a one-time pairing offer of that Hub (paddock://pair?o=…),
	// with full permission, for the device that asked.
	Link     string `json:"link"`
	Platform string `json:"platform"`
	// Persistent: the services start again by themselves (on a Windows
	// computer, when that user logs on). Not on Unix yet: they run
	// detached until the machine restarts.
	Persistent bool `json:"persistent"`
}

// hubPorts are the loopback ports of a Hub's services on its machine
// (the defaults of `paddock gateway`, `paddock agentd`, `paddock hub`);
// tests move them.
var hubPorts = struct{ Gateway, Agentd, Hub int }{3535, 3536, 3537}

// hubStartWait is how long each service has to serve once started.
var hubStartWait = 20 * time.Second

// MakeHub sets the SSH host up as a Hub; step hears each step as it goes.
// name is the device that will pair (its suggested name there).
func (h *Hub) MakeHub(ctx context.Context, host, trust, password, name string, step func(HubStep)) (HubSetup, error) {
	client, err := h.dialHost(ctx, host, trust, password)
	if err != nil {
		return HubSetup{}, err
	}
	defer client.Close()
	return h.setUpHub(ctx, client, name, step)
}

func (h *Hub) setUpHub(ctx context.Context, client *ssh.Client, name string, step func(HubStep)) (HubSetup, error) {
	if step == nil {
		step = func(HubStep) {}
	}
	var cur string
	begin := func(s string) { cur = s; step(HubStep{Step: s, State: "running"}) }
	done := func() { step(HubStep{Step: cur, State: "done"}) }
	fail := func(err error) (HubSetup, error) {
		step(HubStep{Step: cur, State: "failed", Error: err.Error()})
		return HubSetup{}, err
	}

	begin("upload")
	p, err := detectPlatform(client)
	if err != nil {
		return fail(err)
	}
	if p.OS == "windows" {
		return h.setUpWindowsHub(ctx, client, p, name, step, begin, done, fail)
	}
	bin, err := h.opts.Binary(p.OS, p.Arch, func(msg string) { step(HubStep{Step: "upload", State: "running", Detail: msg}) })
	if err != nil {
		return fail(err)
	}
	ver, err := fileVersion(bin)
	if err != nil {
		return fail(err)
	}
	data, err := os.ReadFile(bin)
	if err != nil {
		return fail(err)
	}
	if err := upload(client, p, ver, data); err != nil {
		return fail(fmt.Errorf("upload Paddock: %w", err))
	}
	_, remoteBin := nodePaths(p, ver)
	done()

	begin("start")
	serving := func(port int) bool { return hubServing(ctx, client, port) }
	logs := `"$HOME/` + NodeDir + `"`
	// in the background past the SSH session; `agentd --detach` does that
	// itself and waits until it serves
	bg := func(args, logName string) string {
		return `cd "$HOME" && mkdir -p ` + logs + ` && (nohup "` + remoteBin + `" ` + args + ` >> ` + logs + `/` + logName + ` 2>&1 </dev/null &)`
	}
	cliErr := func(what string, out string, err error) error {
		if sig := killedBy(err); sig != "" {
			msg := fmt.Sprintf("The agent service was stopped by the system as it started (signal %s).", sig)
			if p.OS == "darwin" {
				msg += " On a Mac this usually means its signature was refused."
			}
			return errors.New(msg)
		}
		if out != "" {
			return fmt.Errorf("start %s: %v: %s", what, err, out)
		}
		return fmt.Errorf("start %s: %w", what, err)
	}
	// A CLI that knows `hub --all` runs the whole Hub in one process
	// (what serves already is used as it is); an older one runs the
	// three services.
	type svc struct {
		what string
		port int
		log  string
	}
	services := []svc{{"the gateway", hubPorts.Gateway, "hub-gateway.log"}, {"the agent service", hubPorts.Agentd, ""}, {"the Hub", hubPorts.Hub, "hub.log"}}
	if hubAllKnown(runQuiet(client, `cd "$HOME" && "`+remoteBin+`" hub --help </dev/null`)) {
		for i := range services {
			services[i].what, services[i].log = "the Hub", "hub.log" // one process, one log
		}
		if !serving(hubPorts.Gateway) || !serving(hubPorts.Agentd) || !serving(hubPorts.Hub) {
			if out, err := runQuiet(client, bg("hub --all", "hub.log")); err != nil {
				return fail(cliErr("the Hub", out, err))
			}
		}
	} else {
		if !serving(hubPorts.Gateway) {
			if out, err := runQuiet(client, bg("gateway", "hub-gateway.log")); err != nil {
				return fail(cliErr("the gateway", out, err))
			}
		}
		if !serving(hubPorts.Agentd) {
			if out, err := runQuiet(client, `cd "$HOME" && "`+remoteBin+`" agentd --detach </dev/null`); err != nil {
				return fail(cliErr("the agent service", out, err))
			}
		}
		if !serving(hubPorts.Hub) {
			if out, err := runQuiet(client, bg("hub", "hub.log")); err != nil {
				return fail(cliErr("the Hub", out, err))
			}
		}
	}
	for _, s := range services {
		deadline := time.Now().Add(hubStartWait)
		for !serving(s.port) {
			if time.Now().After(deadline) || ctx.Err() != nil {
				msg := fmt.Sprintf("%s did not start on %s (port %d)", s.what, p.OS+"/"+p.Arch, s.port)
				if s.log != "" {
					if out, _ := runQuiet(client, `tail -n 15 `+logs+`/`+s.log); out != "" {
						msg += ": " + out
					}
				}
				return fail(errors.New(msg))
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
	done()

	begin("pair")
	out, err := runQuiet(client, `cd "$HOME" && "`+remoteBin+`" pair --json --perm full --name '`+shellSafe(name)+`' </dev/null`)
	if err != nil {
		return fail(fmt.Errorf("paddock pair: %v: %s", err, out))
	}
	var offer struct {
		URL string `json:"url"`
	}
	if i := strings.Index(out, "{"); i >= 0 {
		_ = json.Unmarshal([]byte(out[i:]), &offer)
	}
	if !strings.HasPrefix(offer.URL, "paddock://") {
		return fail(fmt.Errorf("paddock pair gave no pairing link: %s", out))
	}
	done()
	return HubSetup{Link: offer.URL, Platform: p.OS + "/" + p.Arch}, nil
}

// hubAllKnown: the CLI's `hub --help` (out, err) names --all, so it runs
// the whole Hub in one process (0.0.22 on).
func hubAllKnown(out string, err error) bool {
	return err == nil && strings.Contains(out, "--all")
}

// hubServing: something listens on the host's loopback port (asked
// through the SSH connection).
func hubServing(ctx context.Context, client *ssh.Client, port int) bool {
	c, err := client.DialContext(ctx, "tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// shellSafe keeps what may stand inside single quotes: letters, digits,
// spaces and . _ -.
func shellSafe(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == ' ', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		}
	}
	return b.String()
}

// MakeHubRequest is POST /v1/nodes/make-hub's body.
type MakeHubRequest struct {
	Host     string `json:"host"`
	Trust    string `json:"trust,omitempty"`
	Password string `json:"password,omitempty"`
	Name     string `json:"name,omitempty"` // the device that will pair
}

// serveMakeHub answers POST /v1/nodes/make-hub: an unknown host key or a
// refused login as POST /v1/nodes does (409, 401); else 200 and lines of
// JSON (HubStep as each step goes, then {"done": true, "link", "platform",
// "persistent"} or {"done": true, "error"}).
func (h *Hub) serveMakeHub(w http.ResponseWriter, r *http.Request) {
	var req MakeHubRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil || strings.TrimSpace(req.Host) == "" {
		writeJSON(w, nil, errors.New("give the ssh host"))
		return
	}
	client, err := h.dialHost(r.Context(), strings.TrimSpace(req.Host), req.Trust, req.Password)
	if err != nil {
		if !writeDialError(w, err) {
			writeJSON(w, nil, err)
		}
		return
	}
	defer client.Close()
	w.Header().Set("Content-Type", "application/x-ndjson")
	enc := json.NewEncoder(w)
	fl, _ := w.(http.Flusher)
	send := func(v any) {
		_ = enc.Encode(v)
		if fl != nil {
			fl.Flush()
		}
	}
	setup, err := h.setUpHub(r.Context(), client, req.Name, func(s HubStep) { send(s) })
	if err != nil {
		send(map[string]any{"done": true, "error": err.Error()})
		return
	}
	send(map[string]any{"done": true, "link": setup.Link, "platform": setup.Platform, "persistent": setup.Persistent})
}

// writeDialError answers an unknown host key (409) or a refused login
// (401) with what the app asks the user; false for another error.
func writeDialError(w http.ResponseWriter, err error) bool {
	var ae *AuthError
	if errors.As(err, &ae) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": ae.Error(), "host": ae.Host, "needs_password": true, "password_refused": ae.Tried})
		return true
	}
	var uh *UnknownHostError
	if errors.As(err, &uh) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": uh.Error(), "host": uh.Host, "fingerprint": uh.Fingerprint})
		return true
	}
	return false
}
