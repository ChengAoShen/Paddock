package nui

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
)

// errCases are raw errors as they reach the pages (each from the code
// path named), and the plain sentence shown; "" keeps the text as it is.
var errCases = []struct{ raw, want string }{
	// SSH (internal/nodes dialSSH, golang.org/x/crypto/ssh)
	{"ssh: handshake failed: ssh: unable to authenticate, attempted methods [none publickey], no supported methods remain",
		"The machine refused the SSH sign-in. Check the user name, and that it accepts your key or password."},
	{"agentd: add node mbp: ssh: handshake failed: ssh: unable to authenticate, attempted methods [none password], no supported methods remain",
		"The machine refused the SSH sign-in. Check the user name, and that it accepts your key or password."},
	{"user@mbp.local: Permission denied (publickey,password).",
		"The machine refused the SSH sign-in. Check the user name, and that it accepts your key or password."},
	{"ssh: handshake failed: knownhosts: key mismatch",
		"The machine's SSH host key changed since it was trusted. If it was reinstalled, remove its old line from ~/.ssh/known_hosts and add it again."},
	{"Host key verification failed.",
		"The machine's SSH host key changed since it was trusted. If it was reinstalled, remove its old line from ~/.ssh/known_hosts and add it again."},
	{"ssh: handshake failed: read tcp 192.168.1.5:50122->192.168.1.20:22: read: connection reset by peer",
		"The SSH connection failed while it was being set up. Check that SSH is running on the machine and try again."},
	{"ssh: handshake failed: EOF",
		"The SSH connection failed while it was being set up. Check that SSH is running on the machine and try again."},

	// Paddock's services, the Hub, nodes (app/client, internal/localhost, internal/nodes)
	{`Get "http://127.0.0.1:3536/v1/sessions": dial tcp 127.0.0.1:3536: connect: connection refused`,
		"Paddock's background service is not running on this machine. Quit and open Paddock again."},
	{`Post "http://localhost:3535/paddock/usage/refresh": dial tcp [::1]:3535: connect: connection refused`,
		"Paddock's background service is not running on this machine. Quit and open Paddock again."},
	{"agentd did not start within 30s:\nlisten tcp 127.0.0.1:3536: bind: address already in use",
		"Paddock's background service did not start. Quit and open Paddock again; the log has the details."},
	{"agentd exited (exit status 1):\npanic: runtime error",
		"Paddock's background service did not start. Quit and open Paddock again; the log has the details."},
	{"hub.lock is held", "Another Paddock Hub is already running with this data folder."},
	{"hub certificate changed: re-join the hub with a new code if it was reinstalled",
		"This Hub's identity changed (it may have been reinstalled). Join it again with a new code."},
	{"hub refused: bad code", "The Hub refused this device. Get a new code on the Hub and try again."},
	{"mdns: hub not found on the local network",
		"No Hub was found on this network. Check that both are on the same network, or type the code."},
	{"agentd: no node mbp", "The machine mbp is not connected to this Hub."},
	{`no node "studio" (nodes: mbp, mini)`, "The machine studio is not connected to this Hub."},
	{"paddock-darwin-arm64.tar.gz does not match the signed SHA256SUMS",
		"The downloaded update did not check out, so it was not installed. Try again."},
	{"could not learn the latest release: Get \"https://dl.paddock.ing/latest.json\": dial tcp: lookup dl.paddock.ing: no such host",
		"Paddock could not check for updates. Check the network and try again."},

	// sign-ins and usage reads (internal/claudebridge, internal/providers)
	{"Claude sign-in expired (Claude Code renews it on its next run)",
		"The Claude sign-in has expired. It renews on this account's next run; if it does not, sign in again."},
	{"no Claude sign-in found: open /Users/x/.claude/.credentials.json: no such file or directory",
		"No Claude sign-in was found. Run claude /login, or sign in from the Quotas page."},
	{"ChatGPT sign-in refresh failed (401); run `codex login` again",
		"The ChatGPT sign-in needs renewing. Run codex login, or sign in again from the Quotas page."},
	{"Grok sign-in expired: run grok login", "The Grok sign-in has expired. Run grok login again."},
	{`usage: HTTP 429: {"type":"error","error":{"type":"rate_limit_error","message":"Rate limited. Please try again later."}}`,
		"The provider is limiting requests right now. Paddock tries again shortly."},
	{"codex usage: HTTP 401", "The provider refused the sign-in or key. Sign in again, or check the key."},
	{"minimax quota: invalid api key (1004)", "The provider refused the sign-in or key. Sign in again, or check the key."},
	{"API key refused", "The provider refused the sign-in or key. Sign in again, or check the key."},
	{"copilot usage: HTTP 403", "The provider refused access for this account."},
	{`anthropic: HTTP 529: {"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`,
		"The provider is overloaded or down right now. Try again in a little while."},
	{"gateway: 503 Service Unavailable no account can serve claude-opus-5-5",
		"The provider is overloaded or down right now. Try again in a little while."},
	{"google refresh: HTTP 500: internal", "The provider had an error on its side. Try again in a little while."},
	{"gateway: 502 Bad Gateway upstream closed", "The provider had an error on its side. Try again in a little while."},

	// the network
	{`Get "https://mbp.local:3537/v1/status": dial tcp: lookup mbp.local: no such host`,
		"That machine name could not be found. Check the spelling, or use its IP address."},
	{"dial tcp 10.0.0.8:22: connect: no route to host",
		"The machine cannot be reached from here. Check that it is on and on the same network (or VPN)."},
	{"dial tcp 192.168.1.20:3537: connect: network is unreachable",
		"The machine cannot be reached from here. Check that it is on and on the same network (or VPN)."},
	{"dial tcp 192.168.1.20:3537: connect: connection refused",
		"Nothing answered at that address. Check that the machine is on and Paddock or SSH is running there."},
	{"dial tcp 192.168.1.20:22: i/o timeout", "It took too long to answer. Check the network and try again."},
	{"context deadline exceeded", "It took too long to answer. Check the network and try again."},
	{`Get "http://127.0.0.1:3536/v1/teams": context deadline exceeded (Client.Timeout exceeded while awaiting headers)`,
		"It took too long to answer. Check the network and try again."},
	{"net/http: TLS handshake timeout", "It took too long to answer. Check the network and try again."},
	{"EOF", "The connection was cut off. Try again; if it keeps happening, check the network."},
	{`Post "http://127.0.0.1:3536/v1/sessions": EOF`, "The connection was cut off. Try again; if it keeps happening, check the network."},
	{"unexpected EOF", "The connection was cut off. Try again; if it keeps happening, check the network."},
	{"write tcp 127.0.0.1:50000->127.0.0.1:3536: write: broken pipe", "The connection was cut off. Try again; if it keeps happening, check the network."},
	{"tls: failed to verify certificate: x509: certificate signed by unknown authority",
		"The secure connection could not be verified. A proxy or the system clock may be the cause."},
	{"context canceled", "The request was cancelled."},

	// what came back
	{"invalid character '<' looking for beginning of value",
		"The answer could not be read. The other side may run another version of Paddock; update it there."},
	{"unexpected end of JSON input",
		"The answer could not be read. The other side may run another version of Paddock; update it there."},
	{"json: cannot unmarshal string into Go value of type []client.Node",
		"The answer could not be read. The other side may run another version of Paddock; update it there."},

	// this machine
	{`exec: "claude": executable file not found in $PATH`, "claude is not installed on this machine, or not on its PATH."},
	{"write /Users/x/.paddock/state.json.tmp: no space left on device", "The disk is full. Free some space and try again."},
	{"listen tcp :3537: bind: address already in use", "The port is already used by another program."},
	{"open /Users/x/.paddock/routes: too many open files", "The system ran out of open files. Quit and open Paddock again."},
	{"open /Users/x/Desktop/a.png: operation not permitted", "Paddock is not allowed to do that here. Check the folder's permissions."},
	{"open /Users/x/a.png: no such file or directory", "A file or folder Paddock needed is not there."},

	// already plain: as they are
	{"Claude Code isn't installed. Install it, then try again.", ""},
	{"a task needs at least one agent", ""},
	{"The sign-in took too long. Start again.", ""},
	{"Not supported by this data source", ""},
}

func TestPlainErrors(t *testing.T) {
	SetLang("en")
	if len(errCases) < 40 {
		t.Fatalf("%d cases", len(errCases))
	}
	for _, c := range errCases {
		got, raw := PlainError(c.raw)
		want, wantRaw := c.want, c.raw
		if want == "" {
			want, wantRaw = c.raw, ""
		}
		if got != want || raw != wantRaw {
			t.Errorf("%q:\n got  %q (raw %q)\n want %q", c.raw, got, raw, want)
		}
	}
	// every sentence in Chinese, filled
	SetLang("zh")
	defer SetLang("en")
	for _, r := range errRules {
		if !HasZh(r.en) {
			t.Errorf("no Chinese for %q", r.en)
		}
	}
	if got, _ := PlainError("agentd: no node mbp"); got != "机器 mbp 没有连接到这个 Hub。" {
		t.Errorf("zh %q", got)
	}
	// ErrText words a raw error too; a Chinese one stays
	if got := ErrText(errors.New("context deadline exceeded")); got != "等待回应超时。请检查网络后重试。" {
		t.Errorf("ErrText %q", got)
	}
	if got := ErrText(fmt.Errorf("%s", "已有同名项目")); got != "已有同名项目" {
		t.Errorf("ErrText %q", got)
	}
}

// TestPrintErrTable prints the table for the report: PRINT_ERRS=1.
func TestPrintErrTable(t *testing.T) {
	if os.Getenv("PRINT_ERRS") == "" {
		t.Skip()
	}
	for _, c := range errCases {
		SetLang("zh")
		zh, _ := PlainError(c.raw)
		SetLang("en")
		en, _ := PlainError(c.raw)
		fmt.Printf("| %s | %s | %s |\n", strings.ReplaceAll(c.raw, "\n", " "), en, zh)
	}
}
