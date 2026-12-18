package nui_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
	_ "paddock/app/nui/pages/agents"
	_ "paddock/app/nui/pages/devices"
	_ "paddock/app/nui/pages/library"
	_ "paddock/app/nui/pages/quotas"
	_ "paddock/app/nui/pages/routing"
)

// The resource pages (quotas, routing, agent programs, devices, the
// library) over the sample workspace.

func TestQuotasPage(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/quotas")
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	tt.Frame()
	for _, s := range []string{"Quotas", "Accounts", "Available", "Tokens today", "ChatGPT Pro", "Claude Max",
		"Found on this machine", "Added through Paddock"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	// The machine's own agent sign-in is in the pool like any other: no
	// note on its card.
	for _, s := range []string{"The same sign-in you use outside Paddock", "Your own sign-in, also used outside the pool"} {
		if tt.HasText(s) {
			t.Errorf("%q on a card", s)
		}
	}
	// the sessions on an account now, and what its plan offers beyond its
	// models
	for _, s := range []string{"1 conversation on it now", "2 conversations on it now"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	// The plan's extras are chips of the account's details, which float
	// by its card as it is clicked; the cards under it stay put.
	under, _ := tt.Find("ChatGPT Pro")
	if tt.HasText("1M context") {
		t.Error("the details show before the card is clicked")
	}
	if err := tt.Click("Claude Max"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	for _, s := range []string{"1M context", "Fast mode"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in the details: %q", s, tt.Texts())
		}
	}
	if after, _ := tt.Find("ChatGPT Pro"); after != under {
		t.Errorf("opening the details moved the next card from %v to %v", under, after)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tt.HasText("1M context") {
		t.Error("Escape did not close the details")
	}
	a.Router.Push("/quotas?add=1")
	tt.Frame()
	if !tt.HasText("Add a subscription or API key") {
		t.Errorf("no add dialog: %q", tt.Texts())
	}
	if !tt.HasText("Cancel") || tt.HasText("Done") || tt.HasText("Choose a provider") {
		t.Errorf("the foot before a choice is Cancel alone: %q", tt.Texts())
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.Router.Path() != "/quotas" {
		t.Errorf("path %q after Close", a.Router.Path())
	}
}

// The add form: a vendor, then signing in (the mock's sign-ins wait
// until something is pasted) or an API key.
func TestQuotasAddSignIn(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/quotas?add=1")
	tt := ui.NewTester(a.View, 1440, 900)
	settle(tt)
	for _, l := range []string{"Choose a vendor", "GitHub Copilot", "Sign in"} {
		if err := tt.Click(l); err != nil {
			t.Fatalf("%s: %v in %q", l, err, tt.Texts())
		}
		settle(tt)
	}
	for _, s := range []string{"WDJB-MJHT", "Open the sign-in page", "https://github.com/login/device", "Waiting for the sign-in…"} {
		if !tt.HasText(s) {
			t.Errorf("copilot: no %q in %q", s, tt.Texts())
		}
	}
	if tt.HasText("Code or address") {
		t.Error("copilot offers a paste box")
	}
	// the sign-in waiting is stopped before another vendor
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	// Claude: both ways; the sign-in finishes with the code pasted
	for _, l := range []string{"GitHub Copilot", "Claude / Anthropic"} {
		if err := tt.Click(l); err != nil {
			t.Fatalf("%s: %v in %q", l, err, tt.Texts())
		}
		settle(tt)
	}
	if !tt.HasText("Sign in with an account") || !tt.HasText("API key") {
		t.Fatalf("no choice of way: %q", tt.Texts())
	}
	if err := tt.Click("Sign in"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click("Code or address"); err != nil {
		t.Fatalf("no paste box: %q", tt.Texts())
	}
	tt.Type("abc#xyz")
	if err := tt.Click("Continue"); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		settle(tt)
	}
	if !tt.HasText("Signed in: you@example.com") {
		t.Errorf("no toast: %q", tt.Texts())
	}
	if tt.HasText("Waiting for the sign-in…") || tt.HasText("Add a subscription or API key") {
		t.Errorf("the sheet did not close: %q", tt.Texts())
	}
	for _, s := range tt.Texts() {
		if strings.Contains(strings.ToLower(s), "terminal") {
			t.Errorf("still speaks of a terminal: %q", s)
		}
	}
}

// resSource is the sample workspace with the actions the mock lacks:
// setting agents up, installing them (at once), the gateway's settings,
// and an SSH host whose key is unknown until trusted. Nothing runs.
type resSource struct {
	*sample.Mock
	setups map[string]client.AgentSetup
}

func newResSource() *resSource {
	return &resSource{Mock: sample.New(false), setups: map[string]client.AgentSetup{}}
}

func (s *resSource) AgentSetup(ctx context.Context, agent string) (*client.AgentSetup, error) {
	v, ok := s.setups[agent]
	if !ok {
		v = client.AgentSetup{Agent: agent, Mode: "pool", Wireable: agent != "claude" && agent != "codex"}
		if agent == "claude" {
			v.Model = "claude/claude-opus-5-5" // its default model, as the Hub says
		}
	}
	return &v, nil
}

func (s *resSource) SetUpAgent(ctx context.Context, agent, mode, model string) (*client.AgentSetup, error) {
	v := client.AgentSetup{Agent: agent, Mode: mode, Model: model, Wireable: true, Wired: mode == "pool"}
	if mode == "pool" && agent != "claude" && agent != "codex" {
		v.Changes = []string{"~/.config/" + agent + "/config.json"}
	}
	s.setups[agent] = v
	return &v, nil
}

func (s *resSource) InstallAgent(ctx context.Context, agent string) (*client.AgentInstall, error) {
	return &client.AgentInstall{Agent: agent, OK: true, Log: "installed"}, nil
}

func (s *resSource) AgentInstallStatus(ctx context.Context, agent string) (*client.AgentInstall, error) {
	return &client.AgentInstall{Agent: agent, OK: true}, nil
}

func (s *resSource) SetFailover(ctx context.Context, mode string) error { return nil }

func (s *resSource) SetTiers(ctx context.Context, group string, t *client.Tiers) error { return nil }

func (s *resSource) AddNode(ctx context.Context, host, name, trust, password string) error {
	if trust == "" {
		return &client.UnknownHostError{Host: host, Fingerprint: "SHA256:q3Vx1d9mFv2c8cPpJ0eYb7nK4QwZ5tRr8sLm2uHa6Xo", Message: "unknown host"}
	}
	return s.Mock.AddNode(ctx, host, name, trust, password)
}

// resBackend is the SourceBackend with the shell's pairing: a QR code to
// show, and two Hubs this device paired with. Nothing is paired.
type resBackend struct {
	*nui.SourceBackend
	revoked  []string
	joined   string
	forwards []nui.PortForward // none unless a test forwards some
}

func (b *resBackend) ForwardPort(node, host string, port int) (nui.PortForward, error) {
	f := nui.PortForward{Node: node, Host: host, Port: port, Local: 50001 + len(b.forwards)}
	b.forwards = append(b.forwards, f)
	return f, nil
}

func (b *resBackend) PortForwards() []nui.PortForward { return b.forwards }

func (b *resBackend) ClosePortForward(local int) error {
	for i, f := range b.forwards {
		if f.Local == local {
			b.forwards = append(b.forwards[:i:i], b.forwards[i+1:]...)
			return nil
		}
	}
	return errors.New("no such forward")
}

func (b *resBackend) CreatePairingOffer(perm string) (*nui.PairingOffer, error) {
	return &nui.PairingOffer{URL: "paddock://pair?o=EXAMPLEOFFER0123456789abcdefghijklmnopqrstuvwxyz",
		Expires: time.Now().Add(10 * time.Minute), Perm: perm}, nil
}

func (b *resBackend) SetDevicePerm(id, perm string) error { return nil }

func (b *resBackend) RevokeDevice(id string) error { b.revoked = append(b.revoked, id); return nil }

func (b *resBackend) Hubs() ([]nui.HubSummary, error) {
	return []nui.HubSummary{
		{ID: "h1", Name: "Studio Mac", Perm: "full", PairedAt: time.Now().Add(-72 * time.Hour), Route: "lan", Current: true},
		{ID: "h2", Name: "build-server", Perm: "approve", PairedAt: time.Now().Add(-240 * time.Hour)},
	}, nil
}

func (b *resBackend) UseHub(id string) error    { return nil }
func (b *resBackend) ForgetHub(id string) error { return nil }

func (b *resBackend) PairWith(offer string) (string, error) {
	b.joined = offer
	return "Studio Mac", nil
}

// newResApp is newApp over resSource and resBackend.
func newResApp(t *testing.T, start string, p nui.Platform) (*nui.App, *resSource) {
	a, src, _ := newResAppB(t, start, p)
	return a, src
}

func newResAppB(t *testing.T, start string, p nui.Platform) (*nui.App, *resSource, *resBackend) {
	t.Helper()
	client.SetLanguage("en", true)
	src := newResSource()
	p.Sample, p.ShellVersion = true, "test"
	b := &resBackend{SourceBackend: nui.NewSourceBackend(src, p)}
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	return a, src, b
}

func TestDevicesPage(t *testing.T) {
	nui.SetLang("en")
	a, _, b := newResAppB(t, "/devices", nui.Platform{})
	tt := ui.NewTester(a.View, 1440, 1000)
	tt.Frame()
	settle(tt)
	for _, s := range []string{"Devices", "Machines", "Studio Mac", "build-server", "Hubs this device can reach", "Phones"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	// An SSH host: its unknown key is shown before it is trusted.
	a.Router.Push("/devices?add=ssh")
	settle(tt)
	if !tt.HasText("Add a machine") {
		t.Fatalf("no SSH dialog: %q", tt.Texts())
	}
	tt.Type("dev@tiny-box")
	settle(tt)
	if err := tt.Click("Add"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.HasText("Trust and add") {
		t.Fatalf("no fingerprint step: %q", tt.Texts())
	}
	if err := tt.Click("Trust and add"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.HasText("dev@tiny-box") {
		t.Errorf("no new node: %q", tt.Texts())
	}
	if a.Router.Path() != "/devices" {
		t.Errorf("path %q after adding", a.Router.Path())
	}
	// Pairing shows a code.
	if err := tt.Click("Phones"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.HasText("Scan with the Paddock app") {
		t.Errorf("no pairing code: %q", tt.Texts())
	}
	_ = b
}

func TestLibraryImport(t *testing.T) {
	nui.SetLang("en")
	a, _ := newResApp(t, "/library?tab=installed", nui.Platform{})
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	settle(tt)
	for _, s := range []string{"Extensions", "Instructions", "MCP servers", "Import"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	for _, step := range []string{"Import", "Agents", "Preview"} {
		if err := tt.Click(step); err != nil {
			t.Fatalf("%s: %v (%q)", step, err, tt.Texts())
		}
		settle(tt)
	}
	if !tt.HasText("All agents") || !tt.HasText("playwright") {
		t.Fatalf("no plan: %q", tt.Texts())
	}
	if err := tt.Click("Import 1 item"); err != nil {
		if err := tt.Click("Select all"); err != nil {
			t.Fatal(err)
		}
		settle(tt)
	}
	var btn string
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "Import ") && strings.HasSuffix(s, "items") {
			btn = s
		}
	}
	if btn != "" {
		if err := tt.Click(btn); err != nil {
			t.Fatal(err)
		}
	}
	settle(tt)
	if !tt.HasText("Imported") {
		t.Fatalf("not imported: %q", tt.Texts())
	}
	if err := tt.Click("Done"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.HasText("playwright") {
		t.Errorf("playwright not in the library: %q", tt.Texts())
	}
}

func TestAgentsPage(t *testing.T) {
	nui.SetLang("en")
	a, src := newResApp(t, "/agents", nui.Platform{})
	tt := ui.NewTester(a.View, 1440, 900)
	settle(tt)
	// The list, and the first program's panel beside it: Claude Code on
	// the pool only (0.0.23), with no Set up and no direct way.
	for _, s := range []string{"Agent programs", "Claude Code", "Codex", "Qwen Code", "Not installed", "Quota pool", "Install", "Model", "For new conversations", "Reasoning effort"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	for _, s := range []string{"Set up", "Defaults", "Own sign-in", "By model", "Save settings"} {
		if tt.HasText(s) {
			t.Errorf("%q shown for Claude Code: %q", s, tt.Texts())
		}
	}
	if p := a.Router.Location(); p != "/agents" {
		t.Errorf("at %s", p)
	}
	// Another program: its way, and Set up through the existing sheet.
	if err := tt.Click("OpenCode"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if p := a.Router.Location(); p != "/agents?program=opencode" {
		t.Errorf("choosing OpenCode went to %s", p)
	}
	if !tt.HasText("Own sign-in") || !tt.HasText("Set up") {
		t.Fatalf("no way or Set up for OpenCode: %q", tt.Texts())
	}
	if err := tt.Click("Set up"); err != nil {
		t.Fatal(err)
	}
	for range 20 {
		tt.Frame()
		if tt.HasText("Set up OpenCode") && tt.HasText("Apply") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !tt.HasText("Set up OpenCode") || !tt.HasText("Apply") {
		t.Fatalf("no setup sheet: %q", tt.Texts())
	}
	// The sheet's Direct sign-in (Click takes the one on top).
	if err := tt.Click("Own sign-in"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Apply"); err != nil {
		t.Fatal(err)
	}
	for range 50 {
		tt.Frame()
		if _, ok := src.setups["opencode"]; ok && tt.HasText("Done") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := src.setups["opencode"].Mode; got != "direct" {
		t.Errorf("opencode set up %q", got)
	}
}

// A program on its own sign-in whose settings Paddock wired to the pool
// says so, with what putting them back does, and 恢复 puts them back.
func TestAgentsPutBack(t *testing.T) {
	nui.SetLang("en")
	a, src := newResApp(t, "/agents?program=opencode", nui.Platform{})
	if err := src.SetDefault(t.Context(), "opencode", client.AgentDefault{Direct: true}); err != nil {
		t.Fatal(err)
	}
	src.setups["opencode"] = client.AgentSetup{Agent: "opencode", Mode: "direct", Wireable: true, Wired: true, Gateway: true, Restore: "changed"}
	a.Refresh()
	tt := ui.NewTester(a.View, 1440, 900)
	settle(tt)
	if !tt.HasText("Its settings still point at the pool and were changed since; only Paddock's part goes back") {
		t.Fatalf("no state of the wiring: %q", tt.Texts())
	}
	if err := tt.Click("Put back"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if got := src.setups["opencode"].Mode; got != "restore" {
		t.Errorf("put back as %q", got)
	}
}

// shotCase is a screenshot of a page in a state.
type shotCase struct {
	name, path, lang string
	dark, phone      bool
	w, h             int
	do               func(t *testing.T, a *nui.App, tt *ui.Tester)
}

// resourceShots renders the resource pages to PNGs for comparing with the
// web: NUI_SHOTS=<dir> go test ./nui -run TestResourceShots.
func TestResourceShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	var cases []shotCase
	for _, pg := range []string{"quotas", "routing", "agents", "devices", "library"} {
		cases = append(cases,
			shotCase{name: pg + "-light-1440", path: "/" + pg, lang: "en", w: 1440, h: 900},
			shotCase{name: pg + "-dark-1440", path: "/" + pg, lang: "en", dark: true, w: 1440, h: 900},
			shotCase{name: pg + "-zh-dark-1440", path: "/" + pg, lang: "zh", dark: true, w: 1440, h: 900},
			shotCase{name: pg + "-light-1080", path: "/" + pg, lang: "en", w: 1080, h: 800},
			shotCase{name: pg + "-zh-light-1080", path: "/" + pg, lang: "zh", w: 1080, h: 800},
			shotCase{name: pg + "-phone-dark", path: "/" + pg, lang: "en", dark: true, phone: true, w: 402, h: 874},
		)
	}
	cases = append(cases, extraShots...)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := newResApp(t, tc.path, nui.Platform{Phone: tc.phone})
			a.SaveSettings(func(s *nui.Settings) { s.Language = tc.lang })
			view := a.View
			if tc.phone {
				view = a.PhoneView(tc.path)
			}
			tt := ui.NewTesterWith(view, tc.w, tc.h, ui.TesterOptions{Dark: tc.dark})
			tt.SetScale(2)
			tt.Frame()
			tt.Frame()
			if tc.do != nil {
				tc.do(t, a, tt)
				settle(tt)
			}
			nuitest.SavePNG(t, filepath.Join(dir, "native-"+tc.name+".png"), tt.Image())
		})
	}
}

// settle draws frames until work off the main thread has landed.
func settle(tt *ui.Tester) {
	for range 6 {
		tt.Frame()
		time.Sleep(15 * time.Millisecond)
	}
}

func click(label string) func(t *testing.T, a *nui.App, tt *ui.Tester) {
	return func(t *testing.T, a *nui.App, tt *ui.Tester) {
		for _, l := range strings.Split(label, "|") {
			if err := tt.Click(l); err != nil {
				t.Fatal(err)
			}
			settle(tt)
		}
	}
}

func toast(t *testing.T, a *nui.App, tt *ui.Tester) { a.Toast(nui.T("Copied")) }

// extraShots are states beyond a page's first look: dialogs, editors.
var extraShots = []shotCase{
	{name: "quotas-add-light", path: "/quotas?add=1", lang: "en", w: 1440, h: 900},
	// a toast, where it sits over a long page
	{name: "settings-toast-zh-1440", path: "/settings", lang: "zh", w: 1440, h: 900, do: toast},
	{name: "settings-toast-zh-1000", path: "/settings", lang: "zh", w: 1000, h: 800, do: toast},
	// the board's approval queue, every card in it
	{name: "board-approvals-zh-1440", path: "/board", lang: "zh", w: 1440, h: 2600},
	{name: "settings-toast-zh-phone", path: "/settings", lang: "zh", phone: true, w: 402, h: 874, do: toast},
	// group/auto's tiers, as its Customise opens them
	{name: "routing-tiers-light", path: "/routing", lang: "en", w: 1440, h: 1600, do: click("Open group/auto")},
	// every program's line of what it does, Pi's among them
	{name: "agents-all-zh-1440", path: "/agents", lang: "zh", w: 1440, h: 1700},
	{name: "agents-all-zh-1000", path: "/agents", lang: "zh", w: 1000, h: 1900},
	{name: "agents-more-light", path: "/agents", lang: "en", w: 1440, h: 1400, do: click("More")},
	{name: "agents-setup-dark", path: "/agents?program=opencode", lang: "en", dark: true, w: 1440, h: 900, do: click("Set up")},
	{name: "agents-program-phone-zh", path: "/agents?program=claude", lang: "zh", phone: true, w: 390, h: 844},
	{name: "agents-machine-light", path: "/agents", lang: "en", w: 1440, h: 900, do: click("Studio Mac")},
	{name: "agents-machine-phone-zh", path: "/agents", lang: "zh", dark: true, phone: true, w: 402, h: 874},
	{name: "devices-pair-light", path: "/devices?area=phones", lang: "en", w: 1440, h: 1000},
	{name: "devices-ssh-dark", path: "/devices?add=ssh", lang: "en", dark: true, w: 1440, h: 900, do: func(t *testing.T, a *nui.App, tt *ui.Tester) {
		tt.Type("dev@tiny-box")
		settle(tt)
		click("Add")(t, a, tt)
	}},
	{name: "devices-invite-zh", path: "/devices?add=invite", lang: "zh", w: 1080, h: 800},
	{name: "devices-ssh-form-zh", path: "/devices?add=ssh", lang: "zh", w: 1080, h: 800},
	{name: "library-import-light", path: "/library?tab=installed", lang: "en", w: 1440, h: 900, do: click("Import")},
	{name: "library-plan-dark", path: "/library?tab=installed", lang: "en", dark: true, w: 1440, h: 900, do: click("Import|Agents|Preview|Details")},
	{name: "library-skills-zh", path: "/library?tab=installed", lang: "zh", w: 1080, h: 800, do: click("导入|技能|Git")},
	{name: "quotas-add-phone", path: "/quotas?add=1", lang: "zh", dark: true, phone: true, w: 402, h: 874},
	{name: "quotas-add-codex-light", path: "/quotas?add=1", lang: "en", w: 1440, h: 900, do: click("Choose a vendor|ChatGPT / OpenAI")},
	{name: "quotas-add-signin-light", path: "/quotas?add=1", lang: "en", w: 1440, h: 900, do: click("Choose a vendor|Claude / Anthropic|Sign in")},
	{name: "quotas-add-signin-dark", path: "/quotas?add=1", lang: "en", dark: true, w: 1440, h: 900, do: click("Choose a vendor|ChatGPT / OpenAI|Sign in")},
	{name: "quotas-add-signin-zh-light", path: "/quotas?add=1", lang: "zh", w: 1080, h: 800, do: click("选择服务商|Claude / Anthropic|登录")},
	{name: "quotas-add-signin-zh-dark", path: "/quotas?add=1", lang: "zh", dark: true, w: 1440, h: 900, do: click("选择服务商|ChatGPT / OpenAI|登录")},
	{name: "quotas-add-copilot-light", path: "/quotas?add=1", lang: "en", w: 1440, h: 900, do: click("Choose a vendor|GitHub Copilot|Sign in")},
	{name: "quotas-add-copilot-zh-dark", path: "/quotas?add=1", lang: "zh", dark: true, w: 1440, h: 900, do: click("选择服务商|GitHub Copilot|登录")},
	{name: "quotas-add-key-dark", path: "/quotas?add=1", lang: "en", dark: true, w: 1440, h: 900, do: click("Choose a vendor|Claude / Anthropic|API key")},
	{name: "quotas-add-key-zh-light", path: "/quotas?add=1", lang: "zh", w: 1440, h: 900, do: click("选择服务商|智谱 GLM")},
	{name: "quotas-add-signin-phone", path: "/quotas?add=1", lang: "zh", dark: true, phone: true, w: 402, h: 874, do: click("选择服务商|ChatGPT / OpenAI|登录")},
}

// Devices lists the ports forwarded to this computer, each with a button
// that closes it; a phone has no such list.
func TestDevicesForwardedPorts(t *testing.T) {
	nui.SetLang("en")
	a, _, b := newResAppB(t, "/devices", nui.Platform{})
	tt := ui.NewTester(a.View, 1440, 1000)
	tt.Frame()
	settle(tt)
	if tt.HasText("Forwarded ports") {
		t.Fatalf("the list shows with nothing forwarded: %q", tt.Texts())
	}
	b.ForwardPort("", "localhost", 3000)
	b.ForwardPort("build-server", "127.0.0.1", 8080)
	b.forwards[1].Conns = 2
	settle(tt)
	for _, s := range []string{"Forwarded ports", "localhost:3000", "on Studio Mac", "Opens here as 127.0.0.1:50001",
		"127.0.0.1:8080", "on build-server", "Opens here as 127.0.0.1:50002 · 2 open", "Close port"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	if err := tt.Click("Close port"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if len(b.forwards) != 1 || b.forwards[0].Port != 8080 {
		t.Fatalf("forwards after closing the first: %+v", b.forwards)
	}
	if tt.HasText("localhost:3000") || !tt.HasText("127.0.0.1:8080") {
		t.Errorf("the list after closing: %q", tt.Texts())
	}
	if err := tt.Click("Close port"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if tt.HasText("Forwarded ports") {
		t.Errorf("the empty list stays: %q", tt.Texts())
	}

	pa, _, pb := newResAppB(t, "/devices", nui.Platform{Phone: true})
	pb.ForwardPort("", "localhost", 3000)
	pt := ui.NewTester(pa.PhoneView("/devices"), 402, 874)
	pt.Frame()
	settle(pt)
	if pt.HasText("Forwarded ports") {
		t.Errorf("a phone lists forwarded ports: %q", pt.Texts())
	}
}
