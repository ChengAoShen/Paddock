package nui

import "paddock/app/client"

// How a session reaches its models, said plainly: through the quota pool,
// on its vendor's own accounts alone (the gateway switching between the
// agent's own sign-ins), or direct on the agent's own sign-in.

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

// RouteLabel is how session a reaches its models: "Quota pool",
// "Direct (Claude sign-in)" or "Claude accounts only".
func RouteLabel(a client.Agent) string {
	switch {
	case a.Only != "":
		return T("{0} accounts only", VendorName(a.Only, ""))
	case a.Direct:
		return T("Direct ({0} sign-in)", VendorName(a.Program, a.ProgramName))
	}
	return T("Quota pool")
}

// RouteTip says what that means for the session, its usage especially.
func RouteTip(a client.Agent) string {
	switch {
	case a.Only != "":
		return T("Through Paddock's gateway, on your own {0} accounts alone: when one runs out the next takes over. Its usage counts on those accounts in Subscriptions.", VendorName(a.Only, ""))
	case a.Direct:
		return T("Talks to {0} itself on your own sign-in, not through Paddock's gateway: the pool does not route it and does not count its usage per session. It draws on that sign-in's own quota.", VendorName(a.Program, a.ProgramName))
	}
	return T("Through Paddock's gateway: routed to the pool's accounts, its usage counted per session.")
}
