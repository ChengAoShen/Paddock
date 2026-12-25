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

// ProviderName names the vendor behind a provider of the pool ("claude",
// "zhipu-coding"): Claude, 智谱 GLM; a provider of the person's own keeps
// its name. kind is the account's, where it has one.
func ProviderName(kind, provider string) string {
	if v := vendorNames[kind]; v != "" {
		return v
	}
	return client.ProviderName(provider, Lang() == "zh")
}

// RouteLabel is how session a reaches its models: "Quota pool",
// "Own Claude sign-in" or "Claude accounts only".
func RouteLabel(a client.Agent) string {
	switch {
	case a.Only != "":
		return T("{0} accounts only", VendorName(a.Only, ""))
	case a.Direct:
		return T("Own {0} sign-in", VendorName(a.Program, a.ProgramName))
	}
	return T("Quota pool")
}

// RouteTip says what that means for the session, its usage especially.
func RouteTip(a client.Agent) string {
	switch {
	case a.Only != "":
		return T("Only your own {0} accounts, the next when one runs out", VendorName(a.Only, ""))
	case a.Direct:
		return T("Uses your own {0} sign-in, not the pool", VendorName(a.Program, a.ProgramName))
	}
	return T("Uses the pool's accounts, usage counted per conversation")
}
