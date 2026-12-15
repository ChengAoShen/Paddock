package selfupdate

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Service records: each of the CLI's services (gateway, agentd, hub) says
// at start how it runs, in <home>/run/<name>.json, so that an update can
// stop it and start the new release the same way (same arguments, folder
// and log) without knowing who started it: make-hub over SSH (nohup on
// Unix, the "Paddock Hub" scheduled task on Windows) or a person.

// Service is how one of the CLI's services runs.
type Service struct {
	Name    string    `json:"name"` // gateway | agentd | hub
	PID     int       `json:"pid"`
	Exe     string    `json:"exe"`
	Args    []string  `json:"args"` // after the executable
	Dir     string    `json:"dir"`
	Port    int       `json:"port"`          // it serves on 127.0.0.1:Port
	Release string    `json:"release"`       // the release it runs
	Log     string    `json:"log,omitempty"` // where its output goes, when known
	Started time.Time `json:"started"`
}

// ServiceOrder is the order the services start in (and stop in reverse).
var ServiceOrder = []string{"gateway", "agentd", "hub"}

func runDir(home string) string { return filepath.Join(home, "run") }

func recordPath(home, name string) string { return filepath.Join(runDir(home), name+".json") }

// RecordService notes that this process is the service name, serving on
// port, running release. Its arguments are os.Args[1:].
func RecordService(home, name string, port int, release string) error {
	return RecordServiceArgs(home, name, port, release, os.Args[1:])
}

// RecordServiceArgs is RecordService with the arguments to start it with
// again (the CLI records a command line in its current form, whatever
// old spelling started it).
func RecordServiceArgs(home, name string, port int, release string, args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	dir, _ := os.Getwd()
	s := Service{Name: name, PID: os.Getpid(), Exe: exe, Args: args, Dir: dir, Port: port,
		Release: release, Log: outputPath(), Started: time.Now().UTC()}
	return writeRecord(home, s)
}

func writeRecord(home string, s Service) error {
	if err := os.MkdirAll(runDir(home), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(s, "", "  ")
	tmp := recordPath(home, s.Name) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, recordPath(home, s.Name))
}

// readRecord is the record of the service name, if any.
func readRecord(home, name string) (Service, bool) {
	b, err := os.ReadFile(recordPath(home, name))
	if err != nil {
		return Service{}, false
	}
	var s Service
	if json.Unmarshal(b, &s) != nil || s.PID <= 0 || s.Name != name {
		return Service{}, false
	}
	return s, true
}

// Running are the services whose record names a live process that is
// still that program (not a process that took its number since).
func Running(home string) []Service {
	var out []Service
	for _, n := range ServiceOrder {
		s, ok := readRecord(home, n)
		if !ok || !alive(s.PID) || !sameProgram(s) {
			continue
		}
		out = append(out, s)
	}
	return out
}

// Stop stops the service s: a polite stop, then a kill after wait.
func Stop(s Service, wait time.Duration) { stopProcess(s.PID, wait) }

// sameProgram: the process s.PID runs s.Exe.
func sameProgram(s Service) bool {
	exe, err := procExe(s.PID)
	if err != nil {
		return false
	}
	if !filepath.IsAbs(exe) && s.Dir != "" {
		exe = filepath.Join(s.Dir, exe) // started as ./paddock (macOS gives the path as typed)
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(exe, s.Exe)
	}
	return exe == s.Exe
}

// serving: something accepts connections on the loopback port.
func serving(port int) bool {
	if port <= 0 {
		return false
	}
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 500*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// logFor is where a restarted service's output goes: where it went (the
// record says, on Linux), else where make-hub puts it (the services of a
// CLI in <x>/.paddock-node/bin log next to it), else in home.
func logFor(home string, s Service) string {
	if s.Log != "" {
		return s.Log
	}
	if s.Name == "agentd" {
		return filepath.Join(home, "agentd.log") // as `agentd --detach` does
	}
	if bin := filepath.Dir(s.Exe); filepath.Base(bin) == "bin" && filepath.Base(filepath.Dir(bin)) == ".paddock-node" {
		name := "hub-" + s.Name + ".log"
		if s.Name == "hub" {
			name = "hub.log"
		}
		return filepath.Join(filepath.Dir(bin), name)
	}
	return filepath.Join(home, s.Name+".log")
}

// outputPath is the file this process's stderr writes to, where the OS
// says (Linux); "" elsewhere or for a terminal.
func outputPath() string {
	if runtime.GOOS != "linux" {
		return ""
	}
	p, err := os.Readlink("/proc/self/fd/2")
	if err != nil || !filepath.IsAbs(p) {
		return ""
	}
	if fi, err := os.Stat(p); err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	return p
}

func (s Service) String() string { return fmt.Sprintf("%s (pid %d, port %d)", s.Name, s.PID, s.Port) }
