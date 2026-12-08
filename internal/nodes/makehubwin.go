package nodes

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode/utf16"

	"golang.org/x/crypto/ssh"
)

// Making a Windows computer the Hub over SSH.
//
// Windows OpenSSH ends the whole process tree of a session (a job object)
// when it closes, so the three services are not started from the session:
// a per-user Scheduled Task ("Paddock Hub", at logon, limited rights, no
// time limit) runs a small PowerShell launcher that starts them hidden and
// keeps them up. The task starts them now and again at each logon of that
// user; it needs no administrator and stores no password, so it does not
// run while that user is logged off.
//
// Every command here is the same under cmd.exe and PowerShell as the SSH
// shell: the shell only ever sees `powershell ... -Command -` (the script
// comes on stdin) or `powershell ... -EncodedCommand <base64>` (the upload,
// whose stdin is the file): no quote, %, $ or ; for the shell to read.

// hubTask is the Scheduled Task's name.
const hubTask = "Paddock Hub"

// hubLauncherName is the launcher script's file name in NodeDir.
const hubLauncherName = "hub-start.ps1"

// psStdin runs a PowerShell script read from stdin.
const psStdin = `powershell -NoProfile -NonInteractive -ExecutionPolicy Bypass -Command -`

// psOK ends a script that went through.
const psOK = "PADDOCK-OK"

// winProbeScript prints the environment's OS and CPU (the same words
// `echo %OS% %PROCESSOR_ARCHITECTURE%` gives under cmd.exe).
const winProbeScript = `$env:OS + ' ' + $env:PROCESSOR_ARCHITECTURE + ' ' + $env:PROCESSOR_ARCHITEW6432`

// psq quotes s as a PowerShell single-quoted string.
func psq(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// psTry is one line of PowerShell that runs stmts and, if one throws,
// prints why on stderr and exits 1.
func psTry(stmts ...string) string {
	return "try { " + strings.Join(stmts, "; ") + " } catch { [Console]::Error.WriteLine($_.Exception.Message); exit 1 }"
}

// psUserPath is the PowerShell expression for a path in the node
// notation (%USERPROFILE%\x\y) or a plain one.
func psUserPath(p string) string {
	if rest, ok := strings.CutPrefix(p, `%USERPROFILE%\`); ok {
		return "(Join-Path $env:USERPROFILE " + psq(rest) + ")"
	}
	return psq(p)
}

// psEncoded is the command that runs script (short: a command line has
// 8191 characters) as -EncodedCommand, keeping stdin free for data.
func psEncoded(script string) string {
	u := utf16.Encode([]rune(script))
	b := make([]byte, 0, len(u)*2)
	for _, r := range u {
		b = append(b, byte(r), byte(r>>8))
	}
	return `powershell -NoProfile -NonInteractive -ExecutionPolicy Bypass -EncodedCommand ` + base64.StdEncoding.EncodeToString(b)
}

func psRun(c *ssh.Client, script string) (string, error) {
	return run(c, psStdin, []byte(script+"\n"))
}

func psRunQuiet(c *ssh.Client, script string) (string, error) {
	s, err := c.NewSession()
	if err != nil {
		return "", err
	}
	defer s.Close()
	var out, errb strings.Builder
	s.Stdout, s.Stderr = &out, &errb
	s.Stdin = strings.NewReader(script + "\n")
	err = s.Run(psStdin)
	return strings.TrimSpace(errb.String() + " " + out.String()), err
}

// nodeDirStmt sets $d, the node directory, in a script.
const nodeDirStmt = `$d = Join-Path $env:USERPROFILE ` + `'` + NodeDir + `'`

func winExistsScript(exe string) string {
	return `if (Test-Path -LiteralPath (Join-Path $env:USERPROFILE ` + psq(NodeDir+`\bin\`+exe) + `)) { 'have' } else { 'missing' }`
}

func winUploadScript(exe string) string {
	return `$p = Join-Path $env:USERPROFILE ` + psq(NodeDir+`\bin\`+exe) + `; ` +
		`New-Item -ItemType Directory -Force -Path (Split-Path $p) | Out-Null; ` +
		`$i = [Console]::OpenStandardInput(); $f = [IO.File]::Create($p + '.tmp'); $i.CopyTo($f); $f.Close(); ` +
		`Move-Item -Force ($p + '.tmp') $p`
}

// winStartScript runs the CLI at bin (node notation) with args in the
// user's home, PADDOCK_HOME set to the node directory.
func winStartScript(bin, args string) string {
	return psTry(
		`Set-Location -LiteralPath $env:USERPROFILE`,
		`$env:PADDOCK_HOME = (Join-Path $env:USERPROFILE `+psq(NodeDir)+`)`,
		`& `+psUserPath(bin)+` `+args,
		`if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }`)
}

// hubServices are the three services of a Hub in the order they start.
func hubServices() []struct {
	Name string
	Port int
} {
	return []struct {
		Name string
		Port int
	}{{"gateway", hubPorts.Gateway}, {"agentd", hubPorts.Agentd}, {"hub", hubPorts.Hub}}
}

// hubLogName is a service's log in NodeDir (its stderr, where the log
// goes, in .err.log).
func hubLogName(service string, stderr bool) string {
	if stderr {
		return "hub-" + service + ".err.log"
	}
	return "hub-" + service + ".log"
}

// hubLauncher is hub-start.ps1: it starts each service that does not
// serve (hidden, logging into NodeDir) and every 10 seconds starts again
// one that exited. It keeps running, so the task does (stopping the task
// stops the three). ASCII only: paths come from the environment.
func hubLauncher(exe string) []string {
	var svc []string
	for _, s := range hubServices() {
		svc = append(svc, fmt.Sprintf("@{n='%s';p=%d}", s.Name, s.Port))
	}
	return []string{
		`$dir = Join-Path $env:USERPROFILE ` + psq(NodeDir),
		`$exe = Join-Path $dir ` + psq(`bin\`+exe),
		`function Up($p) { try { $c = New-Object Net.Sockets.TcpClient; $c.Connect('127.0.0.1', $p); $c.Close(); $true } catch { $false } }`,
		`$svc = @(` + strings.Join(svc, ",") + `)`,
		`$procs = @{}`,
		`while ($true) {`,
		`  foreach ($s in $svc) {`,
		`    $pr = $procs[$s.n]`,
		`    if ((-not (Up $s.p)) -and ((-not $pr) -or $pr.HasExited)) {`,
		`      $o = Join-Path $dir ('hub-' + $s.n + '.log'); $e = Join-Path $dir ('hub-' + $s.n + '.err.log')`,
		`      $procs[$s.n] = Start-Process -FilePath $exe -ArgumentList $s.n -WorkingDirectory $env:USERPROFILE -WindowStyle Hidden -RedirectStandardOutput $o -RedirectStandardError $e -PassThru`,
		`    }`,
		`  }`,
		`  Start-Sleep -Seconds 10`,
		`}`,
	}
}

// winStopScript ends the task (which ends its processes) and any of the
// three services of a Hub still running from this user's NodeDir (not a
// node's agentd, which has --node).
func winStopScript() string {
	return psTry(
		`$n = `+psq(hubTask),
		`if (Get-ScheduledTask -TaskName $n -ErrorAction SilentlyContinue) { Stop-ScheduledTask -TaskName $n -ErrorAction SilentlyContinue }`,
		`$bin = Join-Path $env:USERPROFILE `+psq(NodeDir+`\bin\*`),
		`Get-CimInstance Win32_Process -Filter "Name LIKE 'paddock-%'" | Where-Object { $_.ExecutablePath -like $bin -and $_.CommandLine -match '\s(gateway|agentd|hub)\s*$' -and $_.CommandLine -notmatch '--node' } | ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }`,
		`Start-Sleep -Milliseconds 700`,
		`Write-Output `+psq(psOK))
}

// firewall results the install script prints.
const (
	fwAdded      = "FIREWALL:added"
	fwFailed     = "FIREWALL:failed"
	fwNeedsAdmin = "FIREWALL:needs-admin"
)

// winInstallScript writes the launcher, lets the exe through Windows
// Firewall if the user is an administrator, registers the task (at that
// user's logon, limited rights, no time limit, not stopped on battery) and
// starts it now.
func winInstallScript(exe string) string {
	rule := "name=" + hubTask
	return psTry(
		nodeDirStmt,
		`New-Item -ItemType Directory -Force -Path $d | Out-Null`,
		`$exe = Join-Path $d `+psq(`bin\`+exe),
		`$f = Join-Path $d `+psq(hubLauncherName),
		`$lines = @(`+joinQuoted(hubLauncher(exe))+`)`,
		`Set-Content -LiteralPath $f -Value $lines -Encoding ASCII`,
		`$adm = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)`,
		`if ($adm) { & netsh advfirewall firewall delete rule `+psq(rule)+` | Out-Null; `+
			`& netsh advfirewall firewall add rule `+psq(rule)+` dir=in action=allow ('program=' + $exe) enable=yes profile=private,domain | Out-Null; `+
			`if ($LASTEXITCODE -eq 0) { Write-Output `+psq(fwAdded)+` } else { Write-Output `+psq(fwFailed)+` } } else { Write-Output `+psq(fwNeedsAdmin)+` }`,
		`$u = $env:USERDOMAIN + '\' + $env:USERNAME`,
		`$ps = Join-Path $env:SystemRoot 'System32\WindowsPowerShell\v1.0\powershell.exe'`,
		`$a = New-ScheduledTaskAction -Execute $ps -Argument ('-NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -File "' + $f + '"')`,
		`$t = New-ScheduledTaskTrigger -AtLogOn -User $u`,
		`$s = New-ScheduledTaskSettingsSet -ExecutionTimeLimit ([TimeSpan]::Zero) -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -StartWhenAvailable -MultipleInstances IgnoreNew`,
		`$pr = New-ScheduledTaskPrincipal -UserId $u -LogonType Interactive -RunLevel Limited`,
		`Register-ScheduledTask -TaskName `+psq(hubTask)+` -Action $a -Trigger $t -Settings $s -Principal $pr -Force -ErrorAction Stop | Out-Null`,
		`Start-ScheduledTask -TaskName `+psq(hubTask)+` -ErrorAction Stop`,
		`Write-Output `+psq(psOK))
}

func joinQuoted(lines []string) string {
	q := make([]string, len(lines))
	for i, l := range lines {
		q[i] = psq(l)
	}
	return strings.Join(q, ",")
}

// winLogScript prints the last lines of a service's error log.
func winLogScript(service string) string {
	return `Get-Content -Tail 15 -ErrorAction SilentlyContinue -LiteralPath (Join-Path $env:USERPROFILE ` + psq(NodeDir+`\`+hubLogName(service, true)) + `)`
}

// winPairScript asks the Hub for a pairing link of full permission.
func winPairScript(exe, name string) string {
	return psTry(
		`Set-Location -LiteralPath $env:USERPROFILE`,
		`& (Join-Path $env:USERPROFILE `+psq(NodeDir+`\bin\`+exe)+`) pair --json --perm full --name `+psq(shellSafe(name)),
		`if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }`)
}

// winFirewallNote is said when the Firewall is not opened for the Hub.
const winFirewallNote = "Windows Firewall may block other devices: allow Paddock on the Windows computer (Windows Security > Firewall > Allow an app), or use the relay."

// winLogonNote is said when the services were started.
const winLogonNote = "A scheduled task (" + hubTask + ") keeps the Hub running and starts it again when this user logs on to Windows; it does not run while that user is logged off."

// setUpWindowsHub is MakeHub for a Windows machine.
func (h *Hub) setUpWindowsHub(ctx context.Context, client *ssh.Client, p platform, name string, step func(HubStep),
	begin func(string), done func(), fail func(error) (HubSetup, error)) (HubSetup, error) {
	if p.Arch != "amd64" && p.Arch != "arm64" {
		return fail(fmt.Errorf("this Windows computer has a %s processor: Paddock runs on Windows for x64 and Arm64 only", p.Arch))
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
	exe := p.exe(ver)
	// a running Hub of an earlier run is stopped first: its exe may be the
	// one to replace, and the task is made again below
	if out, err := psRun(client, winStopScript()); err != nil || !strings.Contains(out, psOK) {
		return fail(fmt.Errorf("stop the earlier Hub: %v %s", err, strings.TrimSpace(out)))
	}
	if err := upload(client, p, ver, data); err != nil {
		return fail(fmt.Errorf("upload Paddock: %w", err))
	}
	done()

	begin("start")
	out, err := psRunQuiet(client, winInstallScript(exe))
	if err != nil || !strings.Contains(out, psOK) {
		return fail(fmt.Errorf("start the Hub: %v: %s", err, strings.TrimSpace(strings.ReplaceAll(out, psOK, ""))))
	}
	if strings.Contains(out, fwAdded) {
		step(HubStep{Step: "start", State: "running", Detail: "Windows Firewall now lets Paddock's Hub accept other devices on private and domain networks."})
	} else {
		step(HubStep{Step: "start", State: "running", Detail: winFirewallNote})
	}
	step(HubStep{Step: "start", State: "running", Detail: winLogonNote})
	for _, s := range hubServices() {
		deadline := time.Now().Add(hubStartWait)
		for !hubServing(ctx, client, s.Port) {
			if time.Now().After(deadline) || ctx.Err() != nil {
				msg := fmt.Sprintf("the %s service did not start on %s (port %d)", s.Name, p.OS+"/"+p.Arch, s.Port)
				if out, _ := psRunQuiet(client, winLogScript(s.Name)); out != "" {
					msg += ": " + out
				} else {
					msg += ". The task runs while that user is logged on to Windows: sign in there, or look at " + hubTask + " in Task Scheduler"
				}
				return fail(errors.New(msg))
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
	done()

	begin("pair")
	out, err = psRunQuiet(client, winPairScript(exe, name))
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
	return HubSetup{Link: offer.URL, Platform: p.OS + "/" + p.Arch, Persistent: true}, nil
}
