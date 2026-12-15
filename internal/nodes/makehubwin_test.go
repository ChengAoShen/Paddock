package nodes

import (
	"encoding/base64"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"unicode/utf16"
)

// fakeWindows is a Windows machine's sshd as the Hub sees it: it answers
// the commands by what they are and records them. shell is "cmd" or
// "powershell" (the SSH default shell: under PowerShell `echo %OS%` prints
// itself and uname does not exist).
type fakeWindows struct {
	t     *testing.T
	shell string
	arch  string // PROCESSOR_ARCHITECTURE
	admin bool
	mu    sync.Mutex
	log   []string // what each command was: probe, exists, upload, stop, install, pair
	cmds  []string // the command lines as sent
	have  bool     // the exe is on disk
	lns   []net.Listener
	up    int // bytes uploaded
	// noStart: the task starts nothing
	noStart bool
	// old: the CLI predates `hub --all`
	old bool
	// launcher is the last install script
	launcher string
}

func (f *fakeWindows) listen() {
	for _, s := range hubServices() {
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", s.Port))
		if err != nil {
			f.t.Errorf("fake service: %v", err)
			continue
		}
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				c.Close()
			}
		}()
		f.lns = append(f.lns, ln)
	}
}

func (f *fakeWindows) closeAll() {
	for _, l := range f.lns {
		l.Close()
	}
	f.lns = nil
}

func (f *fakeWindows) exec(cmd string, stdin []byte) (string, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	rec := func(kind string) { f.log = append(f.log, kind); f.cmds = append(f.cmds, cmd) }
	script := string(stdin)
	switch {
	case strings.HasPrefix(cmd, "uname"):
		return "'uname' is not recognized as an internal or external command\r\n", 1
	case strings.HasPrefix(cmd, "echo %OS%"):
		if f.shell == "powershell" {
			return "%OS% %PROCESSOR_ARCHITECTURE% %PROCESSOR_ARCHITEW6432%\r\n", 0
		}
		return "Windows_NT " + f.arch + " %PROCESSOR_ARCHITEW6432%\r\n", 0
	case strings.HasPrefix(cmd, "powershell") && strings.Contains(cmd, "-EncodedCommand "):
		b, _ := base64.StdEncoding.DecodeString(cmd[strings.Index(cmd, "-EncodedCommand ")+len("-EncodedCommand "):])
		u := make([]uint16, len(b)/2)
		for i := range u {
			u[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
		}
		if !strings.Contains(string(utf16.Decode(u)), "OpenStandardInput") {
			f.t.Errorf("encoded command is not the upload: %s", string(utf16.Decode(u)))
		}
		rec("upload")
		f.have, f.up = true, len(stdin)
		return "", 0
	case cmd == psStdin && script == winProbeScript+"\n":
		rec("probe")
		return "Windows_NT " + f.arch + " \r\n", 0
	case cmd == psStdin && strings.HasPrefix(script, "if (Test-Path"):
		rec("exists")
		if f.have {
			return "have\r\n", 0
		}
		return "missing\r\n", 0
	case cmd == psStdin && strings.Contains(script, "Stop-ScheduledTask"):
		rec("stop")
		f.closeAll()
		return psOK + "\r\n", 0
	case cmd == psStdin && strings.Contains(script, " hub --help"):
		rec("help")
		if f.old {
			return "serve paired phones and laptops (LAN + relay)\r\n", 0
		}
		return "serve paired phones and laptops (LAN + relay); --all runs the whole Hub\r\n", 0
	case cmd == psStdin && strings.Contains(script, "Register-ScheduledTask"):
		rec("install")
		f.launcher = script
		out := ""
		if f.admin {
			out = fwAdded + "\r\n"
		} else {
			out = fwNeedsAdmin + "\r\n"
		}
		if !f.noStart {
			f.listen()
		}
		return out + psOK + "\r\n", 0
	case cmd == psStdin && strings.HasPrefix(script, "Get-Content -Tail"):
		rec("log")
		return "", 0
	case cmd == psStdin && strings.Contains(script, " pair --json --perm full --name "):
		rec("pair")
		name := script[strings.Index(script, "--name '")+len("--name '"):]
		name = strings.SplitN(name, "'", 2)[0]
		return fmt.Sprintf(`{"url":"paddock://pair?o=fake-%s","offer":"o1","expires":0}`+"\r\n", strings.ReplaceAll(name, " ", "_")), 0
	}
	f.t.Errorf("unexpected command %q (stdin %q)", cmd, script)
	return "", 1
}

func (f *fakeWindows) kinds() string { return strings.Join(f.log, " ") }

func windowsHub(t *testing.T, shell, arch string, admin bool) (*Hub, *fakeWindows, string) {
	h, srv := makeHubEnv(t, "")
	f := &fakeWindows{t: t, shell: shell, arch: arch, admin: admin}
	t.Cleanup(func() { f.mu.Lock(); f.closeAll(); f.mu.Unlock() })
	srv.Exec = f.exec
	return h, f, trustBox(t, h)
}

// trustBox learns the host key of "box" as the app does.
func trustBox(t *testing.T, h *Hub) string {
	t.Helper()
	_, _, last := makeHub(t, h, MakeHubRequest{Host: "box"})
	fp, _ := last["fingerprint"].(string)
	if fp == "" {
		t.Fatalf("no fingerprint: %v", last)
	}
	return fp
}

func TestMakeHubWindows(t *testing.T) {
	for _, shell := range []string{"cmd", "powershell"} {
		for _, admin := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/admin=%v", shell, admin), func(t *testing.T) {
				h, f, fp := windowsHub(t, shell, "AMD64", admin)
				code, steps, last := makeHub(t, h, MakeHubRequest{Host: "box", Trust: fp, Name: "Studio Mac"})
				if code != 200 || last["error"] != nil {
					t.Fatalf("%d %v; steps %+v", code, last, steps)
				}
				if last["link"] != "paddock://pair?o=fake-Studio_Mac" || last["platform"] != "windows/amd64" || last["persistent"] != true {
					t.Fatalf("last %v", last)
				}
				// the probe differs by shell; the rest is the same
				wantKinds := map[string]string{
					"cmd":        "stop exists upload help install pair",
					"powershell": "probe stop exists upload help install pair",
				}[shell]
				if f.kinds() != wantKinds {
					t.Fatalf("commands %q, want %q", f.kinds(), wantKinds)
				}
				if f.up == 0 {
					t.Fatal("nothing uploaded")
				}
				if !strings.Contains(f.launcher, "a=''hub --all''") || strings.Contains(f.launcher, "a=''agentd''") {
					t.Fatalf("the launcher does not run one hub --all: %s", f.launcher)
				}
				var fw, logon bool
				for _, s := range steps {
					if s.Detail == winFirewallNote {
						fw = true
					}
					if s.Detail == winLogonNote {
						logon = true
					}
				}
				if fw == admin || !logon {
					t.Fatalf("firewall note %v (admin %v), logon note %v: %+v", fw, admin, logon, steps)
				}
				for _, c := range f.cmds {
					assertShellNeutral(t, c)
				}
			})
		}
	}
}

func TestMakeHubWindowsAgain(t *testing.T) {
	h, f, fp := windowsHub(t, "cmd", "ARM64", true)
	for i := 0; i < 2; i++ {
		code, _, last := makeHub(t, h, MakeHubRequest{Host: "box", Trust: fp, Name: "A"})
		if code != 200 || last["link"] != "paddock://pair?o=fake-A" || last["platform"] != "windows/arm64" {
			t.Fatalf("run %d: %d %v", i, code, last)
		}
	}
	// the second run stops the Hub first, finds the exe there, makes the
	// task again and asks for a fresh link
	if want := "stop exists upload help install pair stop exists help install pair"; f.kinds() != want {
		t.Fatalf("commands %q, want %q", f.kinds(), want)
	}
}

// A CLI older than `hub --all` gets the three services, as before.
func TestMakeHubWindowsOlderCLI(t *testing.T) {
	h, f, fp := windowsHub(t, "cmd", "AMD64", false)
	f.old = true
	code, _, last := makeHub(t, h, MakeHubRequest{Host: "box", Trust: fp, Name: "A"})
	if code != 200 || last["link"] != "paddock://pair?o=fake-A" {
		t.Fatalf("%d %v", code, last)
	}
	for _, want := range []string{"a=''gateway''", "a=''agentd''", "a=''hub''"} {
		if !strings.Contains(f.launcher, want) {
			t.Fatalf("launcher lacks %s: %s", want, f.launcher)
		}
	}
}

func TestMakeHubWindowsUnsupportedCPU(t *testing.T) {
	h, f, fp := windowsHub(t, "cmd", "x86", false)
	code, steps, last := makeHub(t, h, MakeHubRequest{Host: "box", Trust: fp})
	e, _ := last["error"].(string)
	if code != 200 || !strings.Contains(e, "386 processor") || strings.Contains(e, "yet") {
		t.Fatalf("%d %v", code, last)
	}
	if ls := steps[len(steps)-1]; ls.State != "failed" || ls.Error != e || f.kinds() != "" {
		t.Fatalf("steps %+v, commands %q", steps, f.kinds())
	}
}

func TestMakeHubWindowsServiceDoesNotStart(t *testing.T) {
	h, f, fp := windowsHub(t, "cmd", "AMD64", false)
	f.noStart = true // e.g. nobody is logged on, so the task does not run
	code, steps, last := makeHub(t, h, MakeHubRequest{Host: "box", Trust: fp})
	e, _ := last["error"].(string)
	if code != 200 || !strings.Contains(e, "gateway service did not start") || !strings.Contains(e, "logged on") || last["link"] != nil {
		t.Fatalf("%d %v", code, last)
	}
	if ls := steps[len(steps)-1]; ls.Step != "start" || ls.State != "failed" || f.kinds() != "stop exists upload help install log" {
		t.Fatalf("steps %+v, commands %q", steps, f.kinds())
	}
}

func assertShellNeutral(t *testing.T, cmd string) {
	t.Helper()
	// what cmd.exe and PowerShell both read as more than a word: the
	// command line is only fixed words (and base64)
	if strings.ContainsAny(cmd, "\"'$%;&|<>^`(){}\n") && !strings.HasPrefix(cmd, "echo %OS%") && !strings.HasPrefix(cmd, "uname") {
		t.Errorf("shell-specific characters in %q", cmd)
	}
}

func TestWindowsCommandBuilders(t *testing.T) {
	cmds := []string{psStdin, psEncoded(winUploadScript("paddock-abc.exe"))}
	for _, c := range cmds {
		assertShellNeutral(t, c)
		if len(c) > 8000 {
			t.Errorf("command line of %d characters", len(c))
		}
	}
	scripts := map[string]string{
		"probe":   winProbeScript,
		"exists":  winExistsScript("paddock-abc.exe"),
		"upload":  winUploadScript("paddock-abc.exe"),
		"start":   winStartScript(`%USERPROFILE%\.paddock-node\bin\paddock-abc.exe`, "agentd --node --detach --listen 127.0.0.1:1 --gateway-listen 127.0.0.1:2"),
		"stop":    winStopScript(),
		"install": winInstallScript("paddock-abc.exe", true),
		"help":    winHubHelpScript("paddock-abc.exe"),
		"pair":    winPairScript("paddock-abc.exe", "Bob's PC; rm -rf $x"),
		"log":     winLogScript("hub"),
	}
	for name, s := range scripts {
		if strings.ContainsAny(s, "\n\r") {
			t.Errorf("%s: more than one line: %q", name, s)
		}
		if strings.Count(s, "{") != strings.Count(s, "}") || strings.Count(s, "(") != strings.Count(s, ")") {
			t.Errorf("%s: unbalanced brackets: %s", name, s)
		}
		if strings.Count(strings.ReplaceAll(s, "''", ""), "'")%2 != 0 {
			t.Errorf("%s: unbalanced quotes: %s", name, s)
		}
	}
	if s := scripts["pair"]; !strings.Contains(s, "--name 'Bobs PC rm -rf x'") {
		t.Errorf("name not made safe: %s", s)
	}
	if s := scripts["start"]; !strings.Contains(s, "& (Join-Path $env:USERPROFILE '.paddock-node\\bin\\paddock-abc.exe') agentd --node") ||
		!strings.Contains(s, "PADDOCK_HOME") {
		t.Errorf("start: %s", s)
	}
	in := scripts["install"]
	for _, want := range []string{"Register-ScheduledTask -TaskName 'Paddock Hub'", "-AtLogOn", "-RunLevel Limited", "-ExecutionTimeLimit ([TimeSpan]::Zero)",
		"IsInRole", "netsh advfirewall firewall add rule 'name=Paddock Hub' dir=in action=allow", "Start-ScheduledTask -TaskName 'Paddock Hub'", "-WindowStyle Hidden -File"} {
		if !strings.Contains(in, want) {
			t.Errorf("install lacks %q: %s", want, in)
		}
	}
	// the launcher keeps each service up, on the Hub's ports, and an
	// apostrophe in a line cannot end its string
	if l := strings.Join(hubLauncher("paddock-abc.exe", true), "\n"); !strings.Contains(l, "a='hub --all'") || strings.Contains(l, "a='gateway'") {
		t.Errorf("one-process launcher:\n%s", l)
	}
	l := strings.Join(hubLauncher("paddock-abc.exe", false), "\n")
	for _, want := range []string{"paddock-abc.exe", fmt.Sprintf("p=%d", hubPorts.Gateway), fmt.Sprintf("p=%d", hubPorts.Hub), "HasExited", "-RedirectStandardError"} {
		if !strings.Contains(l, want) {
			t.Errorf("launcher lacks %q:\n%s", want, l)
		}
	}
	if psq("it's") != "'it''s'" {
		t.Errorf("psq %s", psq("it's"))
	}
	if got := psUserPath(`%USERPROFILE%\a b\c`); got != `(Join-Path $env:USERPROFILE 'a b\c')` {
		t.Errorf("path %s", got)
	}
}

func TestWinArch(t *testing.T) {
	for in, want := range map[string]string{
		"Windows_NT AMD64 ":             "amd64",
		"Windows_NT ARM64 ":             "arm64",
		"Windows_NT x86 AMD64":          "amd64", // a 32-bit process on 64-bit Windows
		"Windows_NT x86 ":               "386",
		"Windows_NT x86 %ARCHITEW6432%": "386",
	} {
		if got := winArch(in); got != want {
			t.Errorf("%q: %s, want %s", in, got, want)
		}
	}
}
