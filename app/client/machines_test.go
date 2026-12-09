package client

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// nodesHub is fakeHub with nodes: the Hub ("Studio") and a node, each
// with its agent programs and versions. newRoutes: it has the per-node
// install route (an older Hub does not).
func nodesHub(t *testing.T, newRoutes bool) (*httptest.Server, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var calls []string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/agents", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"id":"codex","name":"Codex","icon":"codex","command":"codex-acp","installed":true},{"id":"qwen","name":"Qwen Code","icon":"qwen","command":"qwen","installed":false,"install":"npm i -g qwen"}]`)
	})
	mux.HandleFunc("GET /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"id":"s1","agent":"codex","dir":"/src/x","status":"idle"},{"id":"gpu_s2","agent":"codex","dir":"/src/y","status":"idle","node":"gpu"}]`)
	})
	mux.HandleFunc("GET /v1/approvals", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `[]`) })
	mux.HandleFunc("GET /v1/nodes", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"name":"local","label":"Studio","kind":"hub","status":"online","info":{"os":"darwin","arch":"arm64","version":"abc","cpus":8,
			"agents":[{"id":"codex","name":"Codex","installed":true,"version":"0.63.0","acp":true},{"id":"qwen","name":"Qwen Code","installed":false,"acp":true}]}},
			{"name":"gpu","kind":"ssh","host":"gpu.example","status":"online","info":{"os":"linux","arch":"amd64","version":"abc","cpus":32,
			"agents":[{"id":"codex","name":"Codex","installed":true,"version":"0.61.2","acp":true},{"id":"qwen","name":"Qwen Code","installed":false,"acp":true}]}},
			{"name":"laptop","kind":"dial-in","status":"offline"}]`)
	})
	record := func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls = append(calls, r.Method+" "+r.URL.Path)
		mu.Unlock()
		fmt.Fprintf(w, `{"agent":%q,"via":"npm","cmd":"npm i -g qwen","running":%v,"ok":%v,"log":"…"}`, r.PathValue("id"), r.Method == "POST", r.Method == "GET")
	}
	mux.HandleFunc("POST /v1/agents/{id}/install", record)
	mux.HandleFunc("GET /v1/agents/{id}/install", record)
	if newRoutes {
		mux.HandleFunc("POST /v1/nodes/{name}/agents/{id}/install", func(w http.ResponseWriter, r *http.Request) {
			if r.PathValue("name") == "laptop" {
				http.Error(w, `{"error":"node laptop is offline"}`, 400)
				return
			}
			record(w, r)
		})
		mux.HandleFunc("GET /v1/nodes/{name}/agents/{id}/install", record)
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, &calls
}

// A remote Hub's programs are on the Hub's machine, not this desktop;
// every machine's programs come with installed state and version.
func TestLiveMachinesAndPrograms(t *testing.T) {
	srv, calls := nodesHub(t, true)
	l := NewHub(HubOptions{Name: "Studio", Transport: http.DefaultTransport, Gateway: srv.URL, Agentd: srv.URL})
	defer l.Close()
	ctx := context.Background()
	w, err := l.Workspace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Programs) != 2 {
		t.Fatalf("programs %+v", w.Programs)
	}
	for _, p := range w.Programs {
		if p.Device != "Studio" {
			t.Errorf("program %s is on %q, want the Hub's machine (this desktop is %q)", p.ID, p.Device, hostname())
		}
	}
	if w.Programs[0].Version != "0.63.0" {
		t.Errorf("the Hub's codex version %q", w.Programs[0].Version)
	}
	dev := map[string]string{}
	for _, a := range w.Agents {
		dev[a.ID] = a.Device
	}
	if dev["s1"] != "Studio" || dev["gpu_s2"] != "gpu" {
		t.Errorf("agents' machines %v", dev)
	}
	if len(w.Devices) != 3 {
		t.Fatalf("devices %+v", w.Devices)
	}
	hub, gpu, laptop := w.Devices[0], w.Devices[1], w.Devices[2]
	if hub.Kind != "hub" || hub.Name != "Studio" || hub.This {
		t.Errorf("hub device %+v", hub)
	}
	want := []DeviceProgram{{ID: "codex", Name: "Codex", Installed: true, Version: "0.61.2"}, {ID: "qwen", Name: "Qwen Code"}}
	if len(gpu.Installs) != 2 || gpu.Installs[0] != want[0] || gpu.Installs[1] != want[1] || strings.Join(gpu.Programs, ",") != "codex" {
		t.Errorf("gpu programs %+v %v", gpu.Installs, gpu.Programs)
	}
	if hub.Installs[0].Version != "0.63.0" {
		t.Errorf("hub programs %+v", hub.Installs)
	}
	if laptop.Online || len(laptop.Installs) != 0 {
		t.Errorf("offline node %+v", laptop)
	}
	// A member on the Hub's machine is not sent to a node of that name.
	if n := l.nodeName("Studio"); n != "" {
		t.Errorf("the Hub as a node: %q", n)
	}
	if n := l.nodeName("gpu"); n != "gpu" {
		t.Errorf("node gpu: %q", n)
	}

	// Installing: a node's goes through the Hub's route for that node,
	// the Hub's own through the route every Hub has.
	j, err := l.InstallAgentOn(ctx, gpu.ID, "qwen")
	if err != nil || !j.Running || j.Agent != "qwen" {
		t.Fatalf("install on gpu: %+v %v", j, err)
	}
	if j, err = l.AgentInstallStatusOn(ctx, gpu.ID, "qwen"); err != nil || j.Running || !j.OK {
		t.Fatalf("status on gpu: %+v %v", j, err)
	}
	if _, err = l.InstallAgentOn(ctx, hub.ID, "qwen"); err != nil {
		t.Fatal(err)
	}
	if _, err = l.InstallAgentOn(ctx, laptop.ID, "qwen"); err == nil || !strings.Contains(err.Error(), "offline") {
		t.Fatalf("offline node: %v", err)
	}
	got := strings.Join(*calls, "\n")
	if want := "POST /v1/nodes/gpu/agents/qwen/install\nGET /v1/nodes/gpu/agents/qwen/install\nPOST /v1/agents/qwen/install"; got != want {
		t.Fatalf("calls\n%s\nwant\n%s", got, want)
	}
}

// An older Hub has no per-node install: the Hub's own still works, a
// node's says the Hub is too old.
func TestInstallOnNodeOlderHub(t *testing.T) {
	srv, calls := nodesHub(t, false)
	l := NewHub(HubOptions{Name: "Studio", Transport: http.DefaultTransport, Gateway: srv.URL, Agentd: srv.URL})
	defer l.Close()
	ctx := context.Background()
	if _, err := l.InstallAgentOn(ctx, "node:gpu", "qwen"); !errors.Is(err, ErrOldHub) {
		t.Fatalf("want ErrOldHub, got %v", err)
	}
	if _, err := l.AgentInstallStatusOn(ctx, "node:gpu", "qwen"); !errors.Is(err, ErrOldHub) {
		t.Fatalf("want ErrOldHub, got %v", err)
	}
	if j, err := l.InstallAgentOn(ctx, "node:local", "qwen"); err != nil || !j.Running {
		t.Fatalf("the Hub's own install: %+v %v", j, err)
	}
	if got := strings.Join(*calls, ","); got != "POST /v1/agents/qwen/install" {
		t.Fatalf("calls %s", got)
	}
}

// The sample has more than one machine that runs agents, each with what
// it has installed; installing changes that machine only.
func TestMockMachines(t *testing.T) {
	m := NewMock(false)
	defer m.Close()
	ctx := context.Background()
	w, err := m.Workspace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]Device{}
	for _, d := range w.Devices {
		by[d.ID] = d
	}
	find := func(d Device, id string) DeviceProgram {
		for _, x := range d.Installs {
			if x.ID == id {
				return x
			}
		}
		return DeviceProgram{}
	}
	if x := find(by["studio"], "claude"); !x.Installed || x.Version == "" {
		t.Fatalf("the Hub's claude %+v", x)
	}
	if x := find(by["build"], "codex"); !x.Installed || x.Version != "0.61.2" {
		t.Fatalf("the build server's codex %+v", x)
	}
	if x := find(by["build"], "qwen"); x.ID != "qwen" || x.Installed {
		t.Fatalf("the build server's qwen %+v", x)
	}
	if len(by["gpu"].Installs) != 0 {
		t.Fatalf("the offline machine's programs are unknown: %+v", by["gpu"].Installs)
	}
	if _, err := m.InstallAgentOn(ctx, "gpu", "qwen"); err == nil {
		t.Fatal("installing on an offline machine must fail")
	}
	j, err := m.InstallAgentOn(ctx, "build", "qwen")
	if err != nil || !j.Running {
		t.Fatalf("install %+v %v", j, err)
	}
	if j, err = m.AgentInstallStatusOn(ctx, "build", "qwen"); err != nil || !j.OK {
		t.Fatalf("status %+v %v", j, err)
	}
	w, _ = m.Workspace(ctx)
	for _, d := range w.Devices {
		switch x := find(d, "qwen"); d.ID {
		case "build":
			if !x.Installed {
				t.Errorf("not installed on the build server: %+v", d.Installs)
			}
		case "studio":
			if x.Installed {
				t.Error("installed on the Hub too")
			}
		}
	}
}

// On the Hub itself the programs' machine is the Hub's as the device list
// names it ("Studio", its label), not this computer's host name: the
// machine field of New task matched no machine and showed none.
func TestLiveProgramsOnHubsShownName(t *testing.T) {
	srv, _ := nodesHub(t, true)
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL})
	defer l.Close()
	w, err := l.Workspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, d := range w.Devices {
		names[d.Name] = true
	}
	for _, p := range w.Programs {
		if p.Device != "Studio" || !names[p.Device] {
			t.Errorf("program %s is on %q; machines %v", p.ID, p.Device, names)
		}
	}
	// One machine, one name: the Hub (the Subscriptions and Machines
	// pages' "Hub …") and its conversations are named as the device list
	// names it too, not by this computer's host name.
	if w.Hub.Name != "Studio" || w.Here != "Studio" {
		t.Errorf("Hub %q, here %q; machines %v", w.Hub.Name, w.Here, names)
	}
	for _, s := range w.Agents {
		if s.ID == "s1" && s.Device != "Studio" {
			t.Errorf("conversation %s on %q", s.ID, s.Device)
		}
	}
}
