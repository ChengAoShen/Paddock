package nodes

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/ssh"
)

// NodeDir is where an SSH node keeps Paddock: its binaries, its home
// (sessions, agents.json, agentd.log). Separate from a Paddock the user
// may run on that machine themselves.
const NodeDir = ".paddock-node"

// platform is a machine's GOOS/GOARCH.
type platform struct{ OS, Arch string }

func (p platform) exe(version string) string {
	name := "paddock-" + version
	if p.OS == "windows" {
		name += ".exe"
	}
	return name
}

// run runs a command on the host and returns its output.
func run(c *ssh.Client, cmd string, stdin []byte) (string, error) {
	s, err := c.NewSession()
	if err != nil {
		return "", err
	}
	defer s.Close()
	var out, errb bytes.Buffer
	s.Stdout, s.Stderr = &out, &errb
	if stdin != nil {
		s.Stdin = bytes.NewReader(stdin)
	}
	if err := s.Run(cmd); err != nil {
		return out.String(), fmt.Errorf("%s: %v: %s", firstWord(cmd), err, strings.TrimSpace(errb.String()+" "+out.String()))
	}
	return out.String(), nil
}

func firstWord(s string) string {
	if f := strings.Fields(s); len(f) > 0 {
		return f[0]
	}
	return s
}

// detectPlatform asks the host its OS and CPU: uname on Unix, the
// environment on Windows (whose OpenSSH runs cmd.exe).
func detectPlatform(c *ssh.Client) (platform, error) {
	if out, err := run(c, "uname -sm", nil); err == nil {
		f := strings.Fields(out)
		if len(f) == 2 {
			p := platform{OS: strings.ToLower(f[0])}
			switch strings.ToLower(f[1]) {
			case "x86_64", "amd64":
				p.Arch = "amd64"
			case "aarch64", "arm64":
				p.Arch = "arm64"
			case "armv7l", "armv6l":
				p.Arch = "arm"
			case "i386", "i686":
				p.Arch = "386"
			case "riscv64":
				p.Arch = "riscv64"
			default:
				return p, fmt.Errorf("unsupported CPU %q", f[1])
			}
			if strings.HasPrefix(p.OS, "mingw") || strings.HasPrefix(p.OS, "msys") || strings.HasPrefix(p.OS, "cygwin") {
				p.OS = "windows"
			}
			return p, nil
		}
	}
	// cmd.exe expands %OS%; when PowerShell is the SSH shell it prints it
	// as it is, and the PowerShell probe (the same under either shell) tells
	out, err := run(c, "echo %OS% %PROCESSOR_ARCHITECTURE% %PROCESSOR_ARCHITEW6432%", nil)
	if err != nil || !strings.Contains(out, "Windows_NT") {
		out, err = psRun(c, winProbeScript)
	}
	if err == nil && strings.Contains(out, "Windows_NT") {
		return platform{OS: "windows", Arch: winArch(out)}, nil
	}
	return platform{}, fmt.Errorf("cannot tell the host's OS (uname and %%OS%% failed): %v", err)
}

// winArch is the CPU a Windows machine reports in its environment
// (PROCESSOR_ARCHITECTURE, and ARCHITEW6432 for a 32-bit process on a
// 64-bit system): amd64, arm64, or 386 for a 32-bit Windows.
func winArch(out string) string {
	u := strings.ToUpper(out)
	switch {
	case strings.Contains(u, "ARM64"):
		return "arm64"
	case strings.Contains(u, "AMD64"):
		return "amd64"
	case strings.Contains(u, "X86"):
		return "386"
	}
	return "amd64"
}

// paths on the node, in the node's shell syntax.
func nodePaths(p platform, version string) (dir, bin string) {
	if p.OS == "windows" {
		dir = `%USERPROFILE%\` + NodeDir
		return dir, dir + `\bin\` + p.exe(version)
	}
	dir = `$HOME/` + NodeDir
	return dir, dir + "/bin/" + p.exe(version)
}

// upload puts the agentd binary on the node unless it is there already.
func upload(c *ssh.Client, p platform, version string, data []byte) error {
	dir, bin := nodePaths(p, version)
	if p.OS == "windows" {
		if out, err := psRun(c, winExistsScript(p.exe(version))); err == nil && strings.Contains(out, "have") {
			return nil
		}
		_, err := run(c, psEncoded(winUploadScript(p.exe(version))), data)
		return err
	}
	if out, err := run(c, `test -x "`+bin+`" && echo have || echo missing`, nil); err != nil || !strings.Contains(out, "have") {
		if _, err := run(c, `mkdir -p "`+dir+`/bin" && cat > "`+bin+`.tmp" && chmod 755 "`+bin+`.tmp" && mv "`+bin+`.tmp" "`+bin+`"`, data); err != nil {
			return err
		}
	}
	if p.OS == "darwin" {
		// a copy that came by a browser or AirDrop may carry the
		// quarantine, which keeps it from running unattended
		_, _ = run(c, `xattr -d com.apple.quarantine "`+bin+`" 2>/dev/null; true`, nil)
	}
	return nil
}

// start launches `paddock agentd --node` on the node as a detached user
// process (it outlives the SSH connection) and waits until it serves.
func start(c *ssh.Client, p platform, version string, apiPort, gwPort int) error {
	_, bin := nodePaths(p, version)
	return startCLI(c, p, bin, fmt.Sprintf("agentd --node --detach --listen 127.0.0.1:%d --gateway-listen 127.0.0.1:%d", apiPort, gwPort))
}

// startCLI runs the CLI at bin on the node with args, in its home with
// PADDOCK_HOME set to the node's directory; a CLI the system stops as it
// starts (a signature macOS refuses) says so.
func startCLI(c *ssh.Client, p platform, bin, args string) error {
	dir, _ := nodePaths(p, "")
	var out string
	var err error
	if p.OS == "windows" {
		out, err = psRunQuiet(c, winStartScript(bin, args))
	} else {
		out, err = runQuiet(c, `cd "$HOME" && mkdir -p "`+dir+`" && PADDOCK_HOME="`+dir+`" "`+bin+`" `+args+` </dev/null`)
	}
	if err == nil {
		return nil
	}
	if sig := killedBy(err); sig != "" {
		msg := fmt.Sprintf("The agent service was stopped by the system as it started (signal %s).", sig)
		if p.OS == "darwin" {
			msg += " On a Mac this usually means its signature was refused."
		}
		return errors.New(msg)
	}
	if out = strings.TrimSpace(out); out != "" {
		return fmt.Errorf("start the agent service: %v: %s", err, out)
	}
	return fmt.Errorf("start the agent service: %w", err)
}

// runQuiet runs cmd on the host; its error is the command's own (the
// caller names the step), with stdout and stderr returned together.
func runQuiet(c *ssh.Client, cmd string) (string, error) {
	s, err := c.NewSession()
	if err != nil {
		return "", err
	}
	defer s.Close()
	var out, errb bytes.Buffer
	s.Stdout, s.Stderr = &out, &errb
	err = s.Run(cmd)
	return strings.TrimSpace(errb.String() + " " + out.String()), err
}

// signals are the names of the signals a shell reports as 128+n.
var signals = map[int]string{1: "HUP", 2: "INT", 3: "QUIT", 4: "ILL", 6: "ABRT", 9: "KILL", 10: "BUS", 11: "SEGV", 13: "PIPE", 15: "TERM"}

// killedBy is the name of the signal that ended the command of err, from
// the SSH exit signal or the shell's 128+n status; "" otherwise.
func killedBy(err error) string {
	var ee *ssh.ExitError
	if !errors.As(err, &ee) {
		return ""
	}
	if s := ee.Signal(); s != "" {
		return strings.TrimPrefix(s, "SIG")
	}
	if n := ee.ExitStatus(); n > 128 && n < 160 {
		if s, ok := signals[n-128]; ok {
			return s
		}
		return fmt.Sprint(n - 128)
	}
	return ""
}

// findModule finds Paddock's source: the directory with `module paddock`
// at or above the working directory.
func findModule() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	for {
		if b, err := os.ReadFile(filepath.Join(dir, "go.mod")); err == nil {
			if strings.HasPrefix(strings.TrimSpace(string(b)), "module paddock\n") || strings.Contains(string(b), "\nmodule paddock\n") || strings.HasPrefix(string(b), "module paddock") {
				return dir
			}
		}
		up := filepath.Dir(dir)
		if up == dir {
			return ""
		}
		dir = up
	}
}
