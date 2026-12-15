package agentcfg

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"paddock/internal/proc"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Detection is whether and where an agent is installed.
type Detection struct {
	Installed bool   `json:"installed"`
	Path      string `json:"path,omitempty"`
	Version   string `json:"version,omitempty"`
}

var semver = regexp.MustCompile(`\d+\.\d+(?:\.\d+)?(?:[-+][0-9A-Za-z.-]+)?`)

func (e Env) look(bin string) (string, error) {
	if e.LookPath != nil {
		return e.LookPath(bin)
	}
	return exec.LookPath(bin)
}

// Detect finds the agent's binary on PATH and asks it its version.
func Detect(e Env, a *Agent) Detection {
	p, err := e.look(a.Bin)
	if err != nil {
		return Detection{}
	}
	d := Detection{Installed: true, Path: p}
	d.Version = e.version(p, a)
	return d
}

// major is a version's leading number, -1 when unknown.
func major(v string) int {
	n, err := strconv.Atoi(strings.SplitN(v, ".", 2)[0])
	if err != nil {
		return -1
	}
	return n
}

// Installers returns the installers that work on e's OS in the catalog's
// order of preference, those whose tool is missing last.
func Installers(e Env, a *Agent) []Installer {
	var have, rest []Installer
	for _, in := range a.Install {
		if len(in.OS) > 0 && !slices.Contains(in.OS, e.GOOS) {
			continue
		}
		tool := in.Via
		if tool == "script" {
			have = append(have, in)
			continue
		}
		if _, err := e.look(tool); err == nil {
			have = append(have, in)
		} else {
			rest = append(rest, in)
		}
	}
	return append(have, rest...)
}

// Usable reports whether an installer's tool is on PATH.
func Usable(e Env, in Installer) bool {
	if in.Via == "script" {
		return true
	}
	_, err := e.look(in.Via)
	return err == nil
}

// Install runs in with the platform's shell, output to the given writers.
func Install(e Env, in Installer, stdout, stderr io.Writer) error {
	if !Usable(e, in) {
		return fmt.Errorf("%s is not installed", in.Via)
	}
	var cmd *exec.Cmd
	if e.GOOS == "windows" {
		cmd = proc.Hide(exec.Command("powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", in.Cmd))
	} else {
		cmd = proc.Hide(exec.Command("sh", "-c", in.Cmd))
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, stdout, stderr
	return cmd.Run()
}

// run is a program's stdout, with a time limit; a fake Env.Output stands
// in for it in tests.
func (e Env) run(path string, args ...string) ([]byte, error) {
	if e.Output != nil {
		return e.Output(path, args...)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := proc.Hide(exec.CommandContext(ctx, path, args...))
	cmd.Stdin = nil
	return cmd.Output()
}

// version asks the program at path for its version; "" when it cannot say.
func (e Env) version(path string, a *Agent) string {
	args := a.VersionArgs
	if len(args) == 0 {
		args = []string{"--version"}
	}
	out, err := e.run(path, args...)
	if err != nil {
		return ""
	}
	return semver.FindString(string(out))
}
