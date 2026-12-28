package nui

import (
	"regexp"
	"strings"
)

// Errors in plain words: the raw texts of Go, ssh, http and the vendors
// that reach the pages (an error's Error(), a Hub's or a vendor's answer),
// as one sentence that says what happened and what to do. PlainError
// applies them after the agents' protocol errors (acperror.go); ErrText,
// ErrorText and the cards that show an error go through it, and keep the
// raw text for the tooltip or the log. The rules only read the text: the
// errors' values, which code matches on, stay as they are.

// errRule is one kind of raw error: re finds it anywhere in the text; en
// is the sentence, English, whose {0} is re's first group when it has one.
type errRule struct {
	re *regexp.Regexp
	en string
}

func rule(re, en string) errRule { return errRule{regexp.MustCompile(re), en} }

// errRules are tried in order: the narrow ones (a local service, an SSH
// sign-in) before the broad ones (any refused connection, any HTTP 5xx).
var errRules = []errRule{
	// SSH
	rule(`unable to authenticate|no supported methods remain|Permission denied \(publickey`,
		"The machine refused the SSH sign-in. Check the user name, and that it accepts your key or password."),
	rule(`knownhosts: key mismatch|REMOTE HOST IDENTIFICATION HAS CHANGED|Host key verification failed`,
		"The machine's SSH host key changed since it was trusted. If it was reinstalled, remove its old line from ~/.ssh/known_hosts and add it again."),
	rule(`ssh: handshake failed`,
		"The SSH connection failed while it was being set up. Check that SSH is running on the machine and try again."),

	// Paddock's own services and Hub
	rule(`agentd did not start|agentd exited`,
		"Paddock's background service did not start. Quit and open Paddock again; the log has the details."),
	rule(`(127\.0\.0\.1|localhost|\[::1\]):\d+.*connection refused`,
		"Paddock's background service is not running on this machine. Quit and open Paddock again."),
	rule(`hub\.lock is held`,
		"Another Paddock Hub is already running with this data folder."),
	rule(`hub certificate changed`,
		"This Hub's identity changed (it may have been reinstalled). Join it again with a new code."),
	rule(`hub refused`,
		"The Hub refused this device. Get a new code on the Hub and try again."),
	rule(`mdns: hub not found`,
		"No Hub was found on this network. Check that both are on the same network, or type the code."),
	rule(`no node "?([^\s"(]+)"?`,
		"The machine {0} is not connected to this Hub."),
	rule(`does not match the (release's|signed) SHA256SUMS`,
		"The downloaded update did not check out, so it was not installed. Try again."),
	rule(`could not learn the latest release|does not name its latest release`,
		"Paddock could not check for updates. Check the network and try again."),

	// sign-ins
	rule(`Claude sign-in expired`,
		"The Claude sign-in has expired. It renews on this account's next run; if it does not, sign in again."),
	rule(`no Claude sign-in found|Claude sign-in unreadable|not signed in to a Claude account`,
		"No Claude sign-in was found. Run claude /login, or sign in from the Quotas page."),
	rule(`ChatGPT sign-in refresh failed|no ChatGPT sign-in`,
		"The ChatGPT sign-in needs renewing. Run codex login, or sign in again from the Quotas page."),
	rule(`Grok sign-in expired|no Grok sign-in`,
		"The Grok sign-in has expired. Run grok login again."),

	// what vendors answer
	rule(`rate_limit_error|HTTP 429|\b429 Too Many Requests|Too Many Requests`,
		"The provider is limiting requests right now. Paddock tries again shortly."),
	rule(`HTTP 401|\b401 Unauthorized|authentication_error|invalid api key|invalid x-api-key|API key refused|invalid_api_key`,
		"The provider refused the sign-in or key. Sign in again, or check the key."),
	rule(`HTTP 403|\b403 Forbidden|permission_error`,
		"The provider refused access for this account."),
	rule(`overloaded_error|HTTP 529|HTTP 503|\b503 Service Unavailable`,
		"The provider is overloaded or down right now. Try again in a little while."),
	rule(`HTTP 5\d\d|\b50[0-4] (Internal Server Error|Bad Gateway|Gateway Timeout)|"type":\s*"api_error"`,
		"The provider had an error on its side. Try again in a little while."),

	// the network
	rule(`no such host|server misbehaving`,
		"That machine name could not be found. Check the spelling, or use its IP address."),
	rule(`no route to host|network is unreachable|host is down`,
		"The machine cannot be reached from here. Check that it is on and on the same network (or VPN)."),
	rule(`connection refused`,
		"Nothing answered at that address. Check that the machine is on and Paddock or SSH is running there."),
	rule(`initialize: context deadline exceeded`,
		"The agent program did not start in time. If it runs on a Mac, a system prompt may be waiting on that screen: click Allow there, then try again."),
	rule(`i/o timeout|connection timed out|Client\.Timeout exceeded|context deadline exceeded|TLS handshake timeout|timeout awaiting`,
		"It took too long to answer. Check the network and try again."),
	rule(`connection reset by peer|broken pipe|unexpected EOF|use of closed network connection|(^|: )EOF$`,
		"The connection was cut off. Try again; if it keeps happening, check the network."),
	rule(`x509: |tls: failed to verify|certificate signed by unknown authority`,
		"The secure connection could not be verified. A proxy or the system clock may be the cause."),
	rule(`context canceled|request canceled`,
		"The request was cancelled."),

	// what came back
	rule(`invalid character .* looking for beginning of value|unexpected end of JSON input|json: cannot unmarshal`,
		"The answer could not be read. The other side may run another version of Paddock; update it there."),

	// this machine
	rule(`exec: "([^"]+)": executable file not found`,
		"{0} is not installed on this machine, or not on its PATH."),
	rule(`no space left on device`,
		"The disk is full. Free some space and try again."),
	rule(`address already in use`,
		"The port is already used by another program."),
	rule(`too many open files`,
		"The system ran out of open files. Quit and open Paddock again."),
	rule(`permission denied|operation not permitted`,
		"Paddock is not allowed to do that here. Check the folder's permissions."),
	rule(`no such file or directory`,
		"A file or folder Paddock needed is not there."),
}

// poolRules are the quota pool's own refusals: an agent hands them on
// inside an error of its own, and they say more than its code does.
var poolRules = []errRule{
	rule(`No account in the pool serves it`,
		"No account in the quota pool has this model. Choose another model, or add an account on the Quotas page."),
	rule(`The sign-in of (.+?) in the pool ended`,
		"The sign-in of {0} ended. Sign in to it again on the Quotas page, then send the message again."),
}

// plainRaw words a raw error by errRules: the sentence in the views'
// language, and ok when a rule knew it.
func plainRaw(s string) (string, bool) {
	t := strings.TrimSpace(s)
	if t == "" {
		return s, false
	}
	for _, r := range append(poolRules[:len(poolRules):len(poolRules)], errRules...) {
		m := r.re.FindStringSubmatch(t)
		if m == nil {
			continue
		}
		var args []any
		for _, g := range m[1:] {
			args = append(args, g)
		}
		return T(r.en, args...), true
	}
	return s, false
}
