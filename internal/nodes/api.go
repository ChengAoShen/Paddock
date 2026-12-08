package nodes

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// tunnelUpgrade is the Upgrade token of the node tunnel (the remote
// layer's TunnelUpgrade).
const tunnelUpgrade = "paddock-tunnel"

// AddRequest adds a node (POST /v1/nodes).
type AddRequest struct {
	Kind  string `json:"kind"` // ssh (dial-in nodes join with an invite)
	Host  string `json:"host"`
	Name  string `json:"name,omitempty"`
	Trust string `json:"trust,omitempty"` // host key fingerprint the user accepted
	// Password, for a host that refused every key: used once to install
	// the Hub's key there, never stored.
	Password string `json:"password,omitempty"`
}

// routes are the Hub's node endpoints:
//
//	GET    /v1/nodes                    [Status], this machine first (kind "hub")
//	POST   /v1/nodes                    AddRequest -> Status; 409 {error, host, fingerprint} for an unknown host key
//	POST   /v1/nodes/make-hub           MakeHubRequest -> lines of HubStep, then {done, link|error}: set an SSH
//	                                    host up as a Hub and get a pairing link of it (409/401 as POST /v1/nodes)
//	POST   /v1/nodes/invite             {name?} -> {code, expires, fingerprint, listen}
//	GET    /v1/nodes/{name}             Status
//	DELETE /v1/nodes/{name}?stop=1      forget the node (stop: shut its agentd down)
//	GET    /v1/nodes/invite             {listen, port}: where dial-in nodes join (port 0: they cannot)
//	POST   /v1/nodes/{name}/reconnect   reconnect (and redeploy when needed)
//	GET    /v1/nodes/{name}/logs?lines= the node's agentd.log (text)
//	POST   /v1/nodes/{name}/agents/{id}/install  {via?} -> agentd.InstallJob, on that machine ("local": this one)
//	GET    /v1/nodes/{name}/agents/{id}/install  its last install there
//	GET    /v1/nodes/{name}/dirs?path=  folders in a folder of that machine's home (agentd.DirList)
//	POST   /v1/nodes/{name}/signins/import  {kind, key}: add that machine's sign-in to the Hub's pool
//	                                    (ImportSignIn; the gateway's answer)
//	POST   /v1/nodes/{name}/tunnel?host=&port=   Upgrade: paddock-tunnel -> 101, then a TCP connection to that
//	                                    loopback port of the node (this machine's processes only: the remote
//	                                    layer refuses it to devices, who forward ports under its policy)
func (h *Hub) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/nodes", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, h.Statuses(), nil) })
	mux.HandleFunc("POST /v1/nodes", func(w http.ResponseWriter, r *http.Request) {
		var req AddRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			writeJSON(w, nil, err)
			return
		}
		switch req.Kind {
		case "", KindSSH:
		default:
			writeJSON(w, nil, errors.New(`kind must be "ssh"; dial-in nodes join with a code from POST /v1/nodes/invite`))
			return
		}
		st, err := h.AddSSHPassword(r.Context(), req.Host, req.Name, req.Trust, req.Password)
		if err != nil && writeDialError(w, err) {
			return
		}
		writeJSON(w, st, err)
	})
	mux.HandleFunc("POST /v1/nodes/make-hub", h.serveMakeHub)
	mux.HandleFunc("POST /v1/nodes/invite", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Name string `json:"name"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req)
		code, exp, err := h.Invite(req.Name)
		listen, port := h.dialInAddr()
		writeJSON(w, map[string]any{"code": code, "expires": exp.UTC().Format(time.RFC3339), "fingerprint": h.HubFingerprint(), "listen": listen, "port": port}, err)
	})
	// Whether machines can join by invite, and on which port of this
	// machine: what a desktop paired with this Hub asks before it offers
	// to run agents for it (it reaches that port over its device link).
	mux.HandleFunc("GET /v1/nodes/invite", func(w http.ResponseWriter, r *http.Request) {
		listen, port := h.dialInAddr()
		writeJSON(w, map[string]any{"listen": listen, "port": port}, nil)
	})
	mux.HandleFunc("GET /v1/nodes/{name}", func(w http.ResponseWriter, r *http.Request) {
		n := h.node(r.PathValue("name"))
		if n == nil {
			writeJSON(w, nil, errors.New("no session: no node "+r.PathValue("name")))
			return
		}
		writeJSON(w, n.status(), nil)
	})
	mux.HandleFunc("DELETE /v1/nodes/{name}", func(w http.ResponseWriter, r *http.Request) {
		stop, _ := strconv.ParseBool(r.URL.Query().Get("stop"))
		writeJSON(w, map[string]bool{"ok": true}, h.Remove(r.Context(), r.PathValue("name"), stop))
	})
	mux.HandleFunc("GET /v1/nodes/ssh-hosts", func(w http.ResponseWriter, r *http.Request) {
		hosts := h.ConfigHosts()
		if hosts == nil {
			hosts = []SSHHost{}
		}
		writeJSON(w, hosts, nil)
	})
	mux.HandleFunc("PUT /v1/nodes/{name}/label", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Label string `json:"label"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil {
			writeJSON(w, nil, err)
			return
		}
		writeJSON(w, map[string]bool{"ok": true}, h.SetLabel(r.PathValue("name"), req.Label))
	})
	mux.HandleFunc("POST /v1/nodes/{name}/reconnect", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]bool{"ok": true}, h.Reconnect(r.PathValue("name")))
	})
	mux.HandleFunc("POST /v1/nodes/{name}/agents/{id}/install", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Via string `json:"via"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req)
		j, err := h.Install(r.Context(), r.PathValue("name"), r.PathValue("id"), req.Via)
		writeJSON(w, j, err)
	})
	mux.HandleFunc("GET /v1/nodes/{name}/agents/{id}/install", func(w http.ResponseWriter, r *http.Request) {
		j, err := h.InstallStatus(r.Context(), r.PathValue("name"), r.PathValue("id"))
		writeJSON(w, j, err)
	})
	mux.HandleFunc("POST /v1/nodes/{name}/tunnel", func(w http.ResponseWriter, r *http.Request) {
		port, _ := strconv.Atoi(r.URL.Query().Get("port"))
		host := r.URL.Query().Get("host")
		if host == "" {
			host = "127.0.0.1"
		}
		if !strings.EqualFold(r.Header.Get("Upgrade"), tunnelUpgrade) {
			writeJSON(w, nil, errors.New("want Upgrade: "+tunnelUpgrade))
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		up, err := h.DialLoopback(ctx, r.PathValue("name"), host, port)
		cancel()
		if err != nil {
			writeJSON(w, nil, err)
			return
		}
		hj, ok := w.(http.Hijacker)
		if !ok {
			up.Close()
			writeJSON(w, nil, errors.New("this connection cannot be upgraded"))
			return
		}
		conn, buf, err := hj.Hijack()
		if err != nil {
			up.Close()
			return
		}
		_, _ = buf.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: " + tunnelUpgrade + "\r\n\r\n")
		_ = buf.Flush()
		// What the client sent right after its request is in buf already.
		pipe(struct {
			io.Reader
			io.WriteCloser
		}{buf.Reader, conn}, up)
	})
	mux.HandleFunc("POST /v1/nodes/{name}/signins/import", h.serveImportSignIn)
	mux.HandleFunc("GET /v1/nodes/{name}/dirs", func(w http.ResponseWriter, r *http.Request) {
		l, err := h.Dirs(r.Context(), r.PathValue("name"), r.URL.Query().Get("path"))
		writeJSON(w, l, err)
	})
	mux.HandleFunc("GET /v1/nodes/{name}/logs", func(w http.ResponseWriter, r *http.Request) {
		lines, _ := strconv.Atoi(r.URL.Query().Get("lines"))
		s, err := h.Logs(r.Context(), r.PathValue("name"), lines)
		if err != nil {
			writeJSON(w, nil, err)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, s)
	})
}

// reachableAddr is a listener's address as another machine would dial
// it: a wildcard host becomes this machine's LAN address.
func reachableAddr(a net.Addr) string {
	host, port, err := net.SplitHostPort(a.String())
	if err != nil {
		return a.String()
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsUnspecified() {
		return a.String()
	}
	if lan := lanIPv4(); lan != "" {
		return net.JoinHostPort(lan, port)
	}
	return a.String()
}

// lanIPv4 is this machine's first private IPv4 address.
func lanIPv4() string {
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok {
			if ip := n.IP.To4(); ip != nil && ip.IsPrivate() {
				return ip.String()
			}
		}
	}
	return ""
}

// dialInAddr is where dial-in nodes connect: an address to show, and the
// port (0 when this Hub does not accept them).
func (h *Hub) dialInAddr() (string, int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ln == nil {
		return "", 0
	}
	port := 0
	if a, ok := h.ln.Addr().(*net.TCPAddr); ok {
		port = a.Port
	}
	return reachableAddr(h.ln.Addr()), port
}
