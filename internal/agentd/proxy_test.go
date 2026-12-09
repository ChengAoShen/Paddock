package agentd

import (
	"slices"
	"testing"

	"paddock/internal/netproxy"
)

// A session gets this machine's proxy, NO_PROXY naming the gateway's host;
// "off" takes the inherited proxy variables away; the agent's own wins.
func TestProxyEnv(t *testing.T) {
	home := t.TempDir()
	netproxy.SetHome(home)
	t.Cleanup(func() { netproxy.SetHome("") })
	if err := netproxy.Save(home, netproxy.Setting{Mode: netproxy.ModeCustom, URL: "http://proxy.example:3128"}); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"HTTP_PROXY": "http://agents-own:1"}
	unset := proxyEnv(env, "http://hub.lan:3535/only/claude")
	if env["HTTPS_PROXY"] != "http://proxy.example:3128" || env["HTTP_PROXY"] != "http://agents-own:1" ||
		env["NO_PROXY"] != "127.0.0.1,localhost,::1,hub.lan" || len(unset) != 0 {
		t.Fatalf("custom: %v unset %v", env, unset)
	}
	if err := netproxy.Save(home, netproxy.Setting{Mode: netproxy.ModeOff}); err != nil {
		t.Fatal(err)
	}
	env = map[string]string{}
	unset = proxyEnv(env, "")
	if _, ok := env["HTTPS_PROXY"]; ok || !slices.Contains(unset, "HTTPS_PROXY") || !slices.Contains(unset, "https_proxy") || slices.Contains(unset, "NO_PROXY") {
		t.Fatalf("off: %v unset %v", env, unset)
	}
}
