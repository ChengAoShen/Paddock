package nodes

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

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
	out, err := run(c, "echo %OS% %PROCESSOR_ARCHITECTURE%", nil)
	if err == nil && strings.Contains(out, "Windows_NT") {
		p := platform{OS: "windows", Arch: "amd64"}
		if strings.Contains(strings.ToUpper(out), "ARM64") {
			p.Arch = "arm64"
		}
		return p, nil
	}
	return platform{}, fmt.Errorf("cannot tell the host's OS (uname and %%OS%% failed): %v", err)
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
		if out, err := run(c, `if exist "`+bin+`" (echo have) else (echo missing)`, nil); err == nil && strings.Contains(out, "have") {
			return nil
		}
		ps := strings.NewReplacer("%USERPROFILE%", "$env:USERPROFILE").Replace(bin)
		cmd := `powershell -NoProfile -Command "New-Item -ItemType Directory -Force -Path (Split-Path '` + ps + `') | Out-Null; ` +
			`$i=[Console]::OpenStandardInput(); $f=[IO.File]::Create('` + ps + `.tmp'); $i.CopyTo($f); $f.Close(); Move-Item -Force '` + ps + `.tmp' '` + ps + `'"`
		_, err := run(c, cmd, data)
		return err
	}
	if out, err := run(c, `test -x "`+bin+`" && echo have || echo missing`, nil); err == nil && strings.Contains(out, "have") {
		return nil
	}
	_, err := run(c, `mkdir -p "`+dir+`/bin" && cat > "`+bin+`.tmp" && chmod 755 "`+bin+`.tmp" && mv "`+bin+`.tmp" "`+bin+`"`, data)
	return err
}

// start launches `paddock agentd --node` on the node as a detached user
// process (it outlives the SSH connection) and waits until it serves.
func start(c *ssh.Client, p platform, version string, apiPort, gwPort int) error {
	dir, bin := nodePaths(p, version)
	args := fmt.Sprintf("agentd --node --detach --listen 127.0.0.1:%d --gateway-listen 127.0.0.1:%d", apiPort, gwPort)
	var cmd string
	if p.OS == "windows" {
		cmd = `cd /d "%USERPROFILE%" && set "PADDOCK_HOME=` + dir + `" && "` + bin + `" ` + args
	} else {
		cmd = `cd "$HOME" && mkdir -p "` + dir + `" && PADDOCK_HOME="` + dir + `" "` + bin + `" ` + args + ` </dev/null`
	}
	_, err := run(c, cmd, nil)
	return err
}

// BinaryFinder returns the path of a `paddock` binary for a platform.
type BinaryFinder func(goos, goarch string) (string, error)

var buildMu sync.Mutex

// DefaultBinary finds the agentd binary for a node: a prebuilt one in
// home/bin (paddock-GOOS-GOARCH[.exe], e.g. from a release), this
// executable when the node has the same platform, else one built from
// Paddock's source (PADDOCK_SRC, or the module around the working
// directory) with GOOS/GOARCH and CGO_ENABLED=0, kept in home/bin.
func DefaultBinary(home string) BinaryFinder {
	return func(goos, goarch string) (string, error) {
		name := "paddock-" + goos + "-" + goarch
		if goos == "windows" {
			name += ".exe"
		}
		pre := filepath.Join(home, "bin", name)
		if _, err := os.Stat(pre); err == nil {
			return pre, nil
		}
		if goos == runtime.GOOS && goarch == runtime.GOARCH {
			if exe, err := os.Executable(); err == nil && !strings.HasSuffix(strings.TrimSuffix(exe, ".exe"), ".test") {
				return exe, nil
			}
		}
		src := os.Getenv("PADDOCK_SRC")
		if src == "" {
			src = findModule()
		}
		if src == "" {
			return "", fmt.Errorf("no paddock binary for %s/%s: put one at %s, or set PADDOCK_SRC to Paddock's source to build it", goos, goarch, pre)
		}
		buildMu.Lock()
		defer buildMu.Unlock()
		if _, err := os.Stat(pre); err == nil {
			return pre, nil
		}
		if err := os.MkdirAll(filepath.Dir(pre), 0o755); err != nil {
			return "", err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*60e9)
		defer cancel()
		cmd := exec.CommandContext(ctx, "go", "build", "-trimpath", "-ldflags=-s -w", "-o", pre+".tmp", "./cmd/paddock")
		cmd.Dir = src
		cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH="+goarch, "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			return "", fmt.Errorf("build paddock for %s/%s: %v\n%s", goos, goarch, err, out)
		}
		return pre, os.Rename(pre+".tmp", pre)
	}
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
