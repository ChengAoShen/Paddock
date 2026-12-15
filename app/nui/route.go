package nui

import "paddock/app/client"

// How a session reaches its models, said plainly (0.0.22: the model
// decides): direct on its vendor's accounts, or through the gateway for
// another vendor's model or a group. "Accounts only" is a session from
// before 0.0.22 held to its vendor's accounts through the gateway.

// vendorNames name the sign-in of an agent's vendor (what Subscriptions
// calls the account kind).
var vendorNames = map[string]string{"claude": "Claude", "codex": "ChatGPT"}

// VendorName names the vendor whose sign-in agent program uses: Claude,
// ChatGPT, else the program's own name.
func VendorName(program, programName string) string {
	if v := vendorNames[program]; v != "" {
		return v
	}
	if programName != "" {
		return programName
	}
	return program
}

// RouteLabel is how session a reaches its models: "Via gateway",
// "Direct (Claude sign-in)" or "Claude accounts only".
func RouteLabel(a client.Agent) string {
	switch {
	case a.Only != "":
		return T("{0} accounts only", VendorName(a.Only, ""))
	case a.Direct:
		return T("Direct ({0} sign-in)", VendorName(a.Program, a.ProgramName))
	}
	return T("Via gateway")
}

// RouteTip says what that means for the session, its usage especially.
func RouteTip(a client.Agent) string {
	switch {
	case a.Only != "":
		return T("Only your own {0} accounts, the next when one runs out", VendorName(a.Only, ""))
	case a.Direct:
		return T("Talks to {0} itself on one of your accounts, the next when one runs out", VendorName(a.Program, a.ProgramName))
	}
	return T("Another vendor's model or a group: through the gateway, on the same accounts, usage counted per conversation")
}
