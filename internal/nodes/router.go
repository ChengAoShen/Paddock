package nodes

import (
	"context"
	"encoding/base64"
	"fmt"
	"net"
	"net/url"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"paddock/internal/acp"
	"paddock/internal/agentd"
	"paddock/internal/mcpbus"
	"paddock/internal/worktree"
)

var (
	runtimeGOOS   = runtime.GOOS
	runtimeGOARCH = runtime.GOARCH
	numCPU        = runtime.NumCPU
)

var _ agentd.NodeRouter = (*Hub)(nil)

// Owns reports whether id ("<node>_<id>") is a registered node's.
func (h *Hub) Owns(id string) bool {
	name, _, ok := split(id)
	return ok && h.node(name) != nil
}

func (h *Hub) owner(id string) (*node, string, error) {
	name, local, ok := split(id)
	n := h.node(name)
	if !ok || n == nil {
		return nil, "", fmt.Errorf("no session %s", id)
	}
	return n, local, nil
}

// online is the node of id when it is connected.
func (h *Hub) online(id string) (*node, string, *agentd.Remote, error) {
	n, local, err := h.owner(id)
	if err != nil {
		return nil, "", nil, err
	}
	r := n.api()
	if r == nil {
		return nil, "", nil, fmt.Errorf("node %s is offline; its sessions keep running and catch up when it reconnects", n.rec.Name)
	}
	return n, local, r, nil
}

// isSelf says whether name is one of this Hub's own names: its label, the
// computer's name, the host name with or without ".local".
func (h *Hub) isSelf(name string) bool {
	host, _ := os.Hostname()
	for _, own := range []string{h.localLabel(), ComputerName(), host, strings.TrimSuffix(host, ".local")} {
		if own != "" && strings.EqualFold(own, name) {
			return true
		}
	}
	return false
}

// Pick resolves a placement: a node by name, or "auto": the machine
// (this one included) with the lowest load per CPU among those that have
// the agent installed.
func (h *Hub) Pick(name, agent string) (string, error) {
	if agentd.IsLocalNode(name) {
		return "", nil
	}
	if name != "auto" {
		n := h.node(name)
		if n == nil {
			// An app names a machine as it shows it: this Hub by its label
			// or the computer's name, a node by its label. (0.0.8's app sent
			// the Hub's own label and was refused.)
			if h.isSelf(name) {
				return "", nil
			}
			for _, x := range h.list() {
				x.mu.Lock()
				label, real := x.rec.Label, x.rec.Name
				x.mu.Unlock()
				if label != "" && label == name {
					return h.Pick(real, agent)
				}
			}
			var names []string
			for _, x := range h.list() {
				names = append(names, x.rec.Name)
			}
			return "", fmt.Errorf("no node %q (nodes: %s)", name, strings.Join(names, ", "))
		}
		if !n.online() {
			return "", fmt.Errorf("node %s is offline", name)
		}
		return name, nil
	}
	type cand struct {
		name  string
		score float64
	}
	score := func(i Info) float64 {
		cpus := i.CPUs
		if cpus < 1 {
			cpus = 1
		}
		return (float64(i.Sessions) + i.Load) / float64(cpus)
	}
	has := func(list []AgentInfo) bool {
		for _, a := range list {
			if a.ID == agent && a.ACP && a.Installed {
				return true
			}
		}
		return agent == ""
	}
	var cs []cand
	if li := h.localInfo(); has(li.Agents) {
		cs = append(cs, cand{"", score(li)})
	}
	for _, n := range h.list() {
		st := n.status()
		if st.Status == StatusOnline && st.Info != nil && has(st.Info.Agents) {
			cs = append(cs, cand{n.rec.Name, score(*st.Info)})
		}
	}
	if len(cs) == 0 {
		return "", fmt.Errorf("no connected machine has agent %q", agent)
	}
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].score < cs[j].score })
	return cs[0].name, nil
}

// Create starts a session on a node. The Hub picks its id so it can give
// the session the team bus (which authenticates by session id), reached
// through the node's uplink.
func (h *Hub) Create(ctx context.Context, name string, req agentd.CreateRequest) (agentd.Meta, error) {
	n := h.node(name)
	if n == nil {
		return agentd.Meta{}, fmt.Errorf("no node %s", name)
	}
	r := n.api()
	if r == nil {
		return agentd.Meta{}, fmt.Errorf("node %s is offline", name)
	}
	local := newID()
	id := n.ns(local)
	req.Node, req.ID = "", local
	gw := ""
	if st := n.status(); st.Info != nil {
		gw = st.Info.Gateway
	}
	for _, s := range h.m.MCPServers(agentd.Meta{ID: id, Agent: req.Agent, Node: name, SideOf: req.SideOf}) {
		bus := false
		for i, e := range s.Env {
			if e.Name == mcpbus.EnvURL {
				s.Env = append([]acp.EnvVariable(nil), s.Env...)
				s.Env[i].Value, bus = gw, true
			}
		}
		if !bus {
			continue // other MCP servers are this machine's
		}
		s.Command = h.opts.NodeMCPCommand
		req.MCP = append(req.MCP, s)
	}
	if req.Prompt != nil {
		p, err := h.inlineImages(*req.Prompt)
		if err != nil {
			return agentd.Meta{}, err
		}
		req.Prompt = &p
	}
	var meta agentd.Meta
	if err := r.Do(ctx, "POST", "/v1/sessions", req, &meta); err != nil {
		return agentd.Meta{}, err
	}
	meta = n.rewriteMeta(meta)
	n.mu.Lock()
	n.metas[meta.ID] = meta
	follow := !n.following[meta.ID]
	n.following[meta.ID] = true
	n.mu.Unlock()
	_ = h.m.SessionStore().Save(meta)
	if follow {
		go n.follow(context.Background(), r, meta.ID)
	}
	return meta, nil
}

// inlineImages turns images given by attachment hash (the Hub's store)
// into data the node can take.
func (h *Hub) inlineImages(p agentd.PromptRequest) (agentd.PromptRequest, error) {
	imgs := make([]agentd.ImageInput, 0, len(p.Images))
	for _, img := range p.Images {
		if img.Hash != "" && img.Data == "" {
			a, data, err := h.m.Attachment(img.Hash)
			if err != nil {
				return p, fmt.Errorf("image %s: %w", img.Hash, err)
			}
			img = agentd.ImageInput{Data: base64.StdEncoding.EncodeToString(data), MimeType: a.Mime}
		}
		imgs = append(imgs, img)
	}
	p.Images = imgs
	return p, nil
}

func (h *Hub) Session(id string) (agentd.Meta, error) {
	n, _, err := h.owner(id)
	if err != nil {
		return agentd.Meta{}, err
	}
	n.mu.Lock()
	m, ok := n.metas[id]
	m.Offline = n.remote == nil
	n.mu.Unlock()
	if !ok {
		return m, fmt.Errorf("no session %s", id)
	}
	return m, nil
}

func (h *Hub) Sessions() []agentd.Meta {
	var out []agentd.Meta
	for _, n := range h.list() {
		n.mu.Lock()
		for _, m := range n.metas {
			m.Offline = n.remote == nil
			out = append(out, m)
		}
		n.mu.Unlock()
	}
	return out
}

func (h *Hub) Resume(ctx context.Context, id string) (agentd.Meta, error) {
	n, local, r, err := h.online(id)
	if err != nil {
		return agentd.Meta{}, err
	}
	var meta agentd.Meta
	if err := r.Do(ctx, "POST", "/v1/sessions/"+local+"/resume", struct{}{}, &meta); err != nil {
		return meta, err
	}
	meta = n.rewriteMeta(meta)
	n.mu.Lock()
	n.metas[id] = meta
	follow := !n.following[id]
	n.following[id] = true
	n.mu.Unlock()
	if follow {
		go n.follow(context.Background(), r, id)
	}
	return meta, nil
}

func (h *Hub) Prompt(ctx context.Context, id string, req agentd.PromptRequest) error {
	_, local, r, err := h.online(id)
	if err != nil {
		return err
	}
	if req, err = h.inlineImages(req); err != nil {
		return err
	}
	return r.Do(ctx, "POST", "/v1/sessions/"+local+"/prompt", req, nil)
}

func (h *Hub) Unqueue(ctx context.Context, id, qid string) error {
	_, local, r, err := h.online(id)
	if err != nil {
		return err
	}
	return r.Do(ctx, "DELETE", "/v1/sessions/"+local+"/queue/"+qid, nil, nil)
}

func (h *Hub) SessionDo(ctx context.Context, id, method, sub string, body any) error {
	_, local, r, err := h.online(id)
	if err != nil {
		return err
	}
	return r.Do(ctx, method, "/v1/sessions/"+local+"/"+sub, body, nil)
}

func (h *Hub) Cancel(ctx context.Context, id string) error {
	_, local, r, err := h.online(id)
	if err != nil {
		return err
	}
	return r.Do(ctx, "POST", "/v1/sessions/"+local+"/cancel", struct{}{}, nil)
}

func (h *Hub) Stop(ctx context.Context, id string) error {
	_, local, r, err := h.online(id)
	if err != nil {
		return err
	}
	return r.Do(ctx, "POST", "/v1/sessions/"+local+"/stop", struct{}{}, nil)
}

func (h *Hub) Events(ctx context.Context, id string, since int64) (<-chan agentd.Event, error) {
	n, _, err := h.owner(id)
	if err != nil {
		return nil, err
	}
	return n.events(ctx, id, since)
}

func (h *Hub) Approvals() []agentd.Approval {
	var out []agentd.Approval
	for _, n := range h.list() {
		n.mu.Lock()
		for _, a := range n.approvals {
			out = append(out, a)
		}
		n.mu.Unlock()
	}
	return out
}

func (h *Hub) Answer(ctx context.Context, id, decision string) error {
	_, local, r, err := h.online(id)
	if err != nil {
		return err
	}
	return r.Do(ctx, "POST", "/v1/approvals/"+local, map[string]string{"decision": decision}, nil)
}

func (h *Hub) Checkpoints(id string) ([]worktree.Checkpoint, error) {
	_, local, r, err := h.online(id)
	if err != nil {
		return nil, err
	}
	var list []worktree.Checkpoint
	return list, r.Do(context.Background(), "GET", "/v1/sessions/"+local+"/checkpoints", nil, &list)
}

func (h *Hub) Diff(id string, cp int) (string, error) {
	n, local, _, err := h.online(id)
	if err != nil {
		return "", err
	}
	b, err := n.raw(context.Background(), "GET", fmt.Sprintf("/v1/sessions/%s/checkpoints/%d/diff", local, cp), nil)
	return string(b), err
}

func (h *Hub) PreviewRestore(id string, cp int) (worktree.RewindPreview, error) {
	_, local, r, err := h.online(id)
	if err != nil {
		return worktree.RewindPreview{}, err
	}
	var out worktree.RewindPreview
	err = r.Do(context.Background(), "GET", fmt.Sprintf("/v1/sessions/%s/rewind/preview?n=%d", local, cp), nil, &out)
	return out, err
}

func (h *Hub) Restore(id string, cp int) (worktree.Checkpoint, error) {
	_, local, r, err := h.online(id)
	if err != nil {
		return worktree.Checkpoint{}, err
	}
	var out struct {
		Backup worktree.Checkpoint `json:"backup"`
	}
	err = r.Do(context.Background(), "POST", fmt.Sprintf("/v1/sessions/%s/checkpoints/%d/restore", local, cp), struct{}{}, &out)
	return out.Backup, err
}

// Publish queues an event for a node session's log; false when the node
// is offline (the event is dropped).
func (h *Hub) Publish(id, kind string, data any) bool {
	n, local, err := h.owner(id)
	if err != nil || !n.online() {
		return false
	}
	select {
	case n.pub <- pubReq{local: local, kind: kind, data: data}:
		return true
	default:
		return false
	}
}

func (h *Hub) ReadFile(id, path string) ([]byte, error) {
	n, local, _, err := h.online(id)
	if err != nil {
		return nil, err
	}
	return n.raw(context.Background(), "GET", "/v1/node/sessions/"+local+"/file?path="+url.QueryEscape(path), nil)
}

// API is a client of a connected node's agentd API.
func (h *Hub) API(name string) (*agentd.Remote, error) {
	n := h.node(name)
	if n == nil {
		return nil, fmt.Errorf("no node %s", name)
	}
	r := n.api()
	if r == nil {
		return nil, fmt.Errorf("node %s is offline; its sessions keep running and catch up when it reconnects", name)
	}
	return r, nil
}

func (h *Hub) WriteFile(id, path string, data []byte) error {
	n, local, _, err := h.online(id)
	if err != nil {
		return err
	}
	if data == nil {
		data = []byte{}
	}
	_, err = n.raw(context.Background(), "PUT", "/v1/node/sessions/"+local+"/file?path="+url.QueryEscape(path), data)
	return err
}

// Install starts installing an agent program on a machine: this one, or
// a connected node (its agentd's own POST /v1/agents/{id}/install).
func (h *Hub) Install(ctx context.Context, name, agent, via string) (agentd.InstallJob, error) {
	if agentd.IsLocalNode(name) {
		return h.m.Install(agent, via)
	}
	r, err := h.API(name)
	if err != nil {
		return agentd.InstallJob{}, err
	}
	var j agentd.InstallJob
	return j, r.Do(ctx, "POST", "/v1/agents/"+url.PathEscape(agent)+"/install", map[string]string{"via": via}, &j)
}

// InstallStatus is the last install of an agent program on a machine.
func (h *Hub) InstallStatus(ctx context.Context, name, agent string) (agentd.InstallJob, error) {
	if agentd.IsLocalNode(name) {
		j, ok := h.m.InstallStatus(agent)
		if !ok {
			return j, fmt.Errorf("no session: no install of %s", agent)
		}
		return j, nil
	}
	r, err := h.API(name)
	if err != nil {
		return agentd.InstallJob{}, err
	}
	var j agentd.InstallJob
	return j, r.Do(ctx, "GET", "/v1/agents/"+url.PathEscape(agent)+"/install", nil, &j)
}

// Dirs lists the folders in a folder of a machine: this one
// (Manager.ListFolders), or a connected node's (its agentd's GET
// /v1/dirs), which has dirsWait to answer.
func (h *Hub) Dirs(ctx context.Context, name, path string) (agentd.DirList, error) {
	if agentd.IsLocalNode(name) {
		return h.m.ListFolders(path)
	}
	r, err := h.API(name)
	if err != nil {
		return agentd.DirList{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, dirsWait)
	defer cancel()
	var l agentd.DirList
	err = r.Do(ctx, "GET", "/v1/dirs?path="+url.QueryEscape(path), nil, &l)
	switch {
	case err != nil && strings.Contains(err.Error(), "404 Not Found"):
		err = fmt.Errorf("node %s runs an older Paddock that cannot list its folders; update it, or type the path", name)
	case err != nil && ctx.Err() != nil:
		err = fmt.Errorf("node %s did not answer in time (an older Paddock waits while that machine asks to allow the folder): type the path, or pick another folder", name)
	}
	return l, err
}

// dirsWait bounds a node's folder listing: one older than the bounded
// listing waits while its system asks to allow a folder, and the device
// gave up first with a bare timeout.
var dirsWait = 8 * time.Second

// forwardChannel is the channel a Hub opens on a dial-in node for a
// connection to a port of the node's own loopback (an SSH node's sshd
// does that itself, as direct-tcpip).
const forwardChannel = "paddock-forward"

// forwardMsg is forwardChannel's payload.
type forwardMsg struct {
	Host string
	Port uint32
}

// loopbackHosts are the addresses to try for a loopback host name:
// "localhost" on IPv4 and then IPv6, as servers listen on either. Nil
// for a host that is not the machine's own.
func loopbackHosts(host string) []string {
	switch strings.ToLower(strings.Trim(host, "[]")) {
	case "127.0.0.1":
		return []string{"127.0.0.1"}
	case "::1":
		return []string{"::1"}
	case "localhost":
		return []string{"127.0.0.1", "::1"}
	}
	return nil
}

// DialLoopback connects to a port of a connected node's own loopback,
// over the Hub's connection to it: the port forwards of devices (the
// remote layer's forward service) and of this machine's desktop.
func (h *Hub) DialLoopback(ctx context.Context, name, host string, port int) (net.Conn, error) {
	hosts := loopbackHosts(host)
	if hosts == nil {
		return nil, fmt.Errorf("only the node's own localhost can be reached, not %q", host)
	}
	if port < 1 || port > 65535 {
		return nil, fmt.Errorf("no port %d", port)
	}
	n := h.node(name)
	if n == nil {
		return nil, fmt.Errorf("no node %s", name)
	}
	n.mu.Lock()
	client, kind := n.client, n.rec.Kind
	n.mu.Unlock()
	if client == nil {
		return nil, fmt.Errorf("node %s is offline", name)
	}
	var err error
	for _, hst := range hosts {
		var conn net.Conn
		if kind == KindSSH {
			conn, err = client.DialContext(ctx, "tcp", net.JoinHostPort(hst, strconv.Itoa(port)))
		} else {
			var ch ssh.Channel
			var reqs <-chan *ssh.Request
			ch, reqs, err = client.OpenChannel(forwardChannel, ssh.Marshal(forwardMsg{Host: hst, Port: uint32(port)}))
			if err == nil {
				go ssh.DiscardRequests(reqs)
				conn = chanConn{ch}
			} else if oe, ok := err.(*ssh.OpenChannelError); ok && oe.Reason == ssh.UnknownChannelType {
				return nil, fmt.Errorf("node %s runs an older Paddock that cannot forward ports: update it", name)
			}
		}
		if err == nil {
			return conn, nil
		}
	}
	return nil, fmt.Errorf("%s port %d: %w", name, port, err)
}
