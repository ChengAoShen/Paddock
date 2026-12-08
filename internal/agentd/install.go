package agentd

import (
	"errors"
	"net/http"
	"sync"
	"time"

	"paddock/internal/agentcfg"
)

// One-click install of an agent (the Agent programs page): the best of the
// catalog's installers for this machine (npm, brew, winget, the vendor's
// script…) runs in the background; the page polls the job.
//
//	POST /v1/agents/{id}/install   {"via": "npm"} (optional) -> InstallJob
//	GET  /v1/agents/{id}/install   the last job of that agent, or 404

// InstallJob is one install run.
type InstallJob struct {
	Agent   string    `json:"agent"`
	Via     string    `json:"via"`
	Cmd     string    `json:"cmd"`
	Running bool      `json:"running"`
	OK      bool      `json:"ok"`
	Error   string    `json:"error,omitempty"`
	Log     string    `json:"log"` // the output's last 16 KB
	Started time.Time `json:"started"`
	Ended   time.Time `json:"ended,omitzero"`
}

type installs struct {
	mu   sync.Mutex
	jobs map[string]*InstallJob
	done []func(id string) // OnInstall's
}

// OnInstall has fn called when an install ends, whatever its result: the
// machine's list of agent programs (and their versions) is stale then.
func (m *Manager) OnInstall(fn func(id string)) {
	m.installs.mu.Lock()
	m.installs.done = append(m.installs.done, fn)
	m.installs.mu.Unlock()
}

const installLogMax = 16 << 10

// jobLog collects a job's output, keeping the tail.
type jobLog struct {
	in *installs
	j  *InstallJob
}

func (l jobLog) Write(p []byte) (int, error) {
	l.in.mu.Lock()
	defer l.in.mu.Unlock()
	s := l.j.Log + string(p)
	if len(s) > installLogMax {
		s = s[len(s)-installLogMax:]
	}
	l.j.Log = s
	return len(p), nil
}

// catalogID is the agent's id in agentcfg's catalog.
func catalogID(id string) string {
	if id == "antigravity" {
		return "agy"
	}
	return id
}

// Install starts installing agent id; via picks the installer ("" = the
// best usable one).
func (m *Manager) Install(id, via string) (InstallJob, error) {
	a := agentcfg.Find(catalogID(id))
	if a == nil {
		return InstallJob{}, &httpError{code: http.StatusNotFound, err: errors.New("no installer known for " + id)}
	}
	e := agentcfg.System()
	var pick *agentcfg.Installer
	for _, in := range agentcfg.Installers(e, a) {
		if (via == "" || in.Via == via) && agentcfg.Usable(e, in) {
			pick = &in
			break
		}
	}
	if pick == nil {
		return InstallJob{}, errors.New("no installer for " + a.Name + " works on this machine (needs npm, brew or a shell)")
	}
	in := &m.installs
	in.mu.Lock()
	if in.jobs == nil {
		in.jobs = map[string]*InstallJob{}
	}
	if j := in.jobs[id]; j != nil && j.Running {
		cp := *j
		in.mu.Unlock()
		return cp, nil
	}
	j := &InstallJob{Agent: id, Via: pick.Via, Cmd: pick.Cmd, Running: true, Log: "$ " + pick.Cmd + "\n", Started: time.Now()}
	in.jobs[id] = j
	cp := *j
	in.mu.Unlock()
	go func(inst agentcfg.Installer) {
		w := jobLog{in, j}
		err := agentcfg.Install(e, inst, w, w)
		in.mu.Lock()
		j.Running, j.Ended, j.OK = false, time.Now(), err == nil
		if err != nil {
			j.Error = err.Error()
		}
		done := in.done
		in.mu.Unlock()
		for _, fn := range done {
			fn(id)
		}
		m.log.Info("agent install", "agent", id, "via", inst.Via, "err", err)
	}(*pick)
	return cp, nil
}

// InstallStatus is agent id's last install job.
func (m *Manager) InstallStatus(id string) (InstallJob, bool) {
	in := &m.installs
	in.mu.Lock()
	defer in.mu.Unlock()
	if j := in.jobs[id]; j != nil {
		return *j, true
	}
	return InstallJob{}, false
}
