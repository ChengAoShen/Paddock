package nui_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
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
	for _, s := range []string{"Subscriptions", "Accounts", "Available", "Tokens today", "ChatGPT Pro", "Claude Max", "Type"} {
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
	for _, s := range []string{"1 conversation on it now", "2 conversations on it now", "1M context", "Fast mode"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	a.Router.Push("/quotas?add=1")
	tt.Frame()
	if !tt.HasText("Add a subscription or API key") {
		t.Errorf("no add dialog: %q", tt.Texts())
	}
	if !tt.HasText("Choose a provider") || tt.HasText("Done") {
		t.Errorf("the primary button before a choice: %q", tt.Texts())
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
	if tt.HasText("Waiting for the sign-in…") || !tt.HasText("Choose a vendor") {
		t.Errorf("form not reset: %q", tt.Texts())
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
	*client.Mock
	setups map[string]client.AgentSetup
}

func newResSource() *resSource {
	return &resSource{Mock: client.NewMock(false), setups: map[string]client.AgentSetup{}}
}

func (s *resSource) AgentSetup(ctx context.Context, agent string) (*client.AgentSetup, error) {
	v, ok := s.setups[agent]
	if !ok {
		v = client.AgentSetup{Agent: agent, Mode: "pool", Wireable: agent != "claude" && agent != "codex"}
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
	img := image.NewGray(image.Rect(0, 0, 29, 29))
	for i := range img.Pix {
		if (i*7+i/29*3)%5 < 2 {
			img.Pix[i] = 255
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return &nui.PairingOffer{URL: "paddock://pair?o=EXAMPLEOFFER0123456789abcdefghijklmnopqrstuvwxyz", QR: buf.Bytes(),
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
	client.Language, client.EnglishRoles = "en", true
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
	for _, s := range []string{"Devices", "Machines", "Studio Mac", "build-server", "Paired devices", "Hubs this device can reach", "Pair a device"} {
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
	if err := tt.Click("Pair a device"); err != nil {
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
	a, _ := newResApp(t, "/library", nui.Platform{})
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	settle(tt)
	for _, s := range []string{"Library", "Instructions", "MCP servers", "Import"} {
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
	tt.Frame()
	tt.Frame()
	for _, s := range []string{"Agent programs", "Claude Code", "Codex", "Quota pool", "Set up", "Defaults"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	// Defaults open under the row.
	if err := tt.Click("Defaults"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Default model") || !tt.HasText("Reasoning effort") {
		t.Errorf("no defaults editor: %q", tt.Texts())
	}
	// Set up through the pool.
	if err := tt.Click("Set up"); err != nil {
		t.Fatal(err)
	}
	for range 20 {
		tt.Frame()
		if tt.HasText("Set up Claude Code") && tt.HasText("Apply") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	// The sheet offers the defaults' ways by their names (the editor
	// behind it does too: Click takes the one on top).
	if !tt.HasText("Set up Claude Code") || !tt.HasText("Apply") || !tt.HasText("Quota pool") || !tt.HasText("Direct sign-in") {
		t.Fatalf("no setup sheet: %q", tt.Texts())
	}
	if err := tt.Click("Direct sign-in"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Apply"); err != nil {
		t.Fatal(err)
	}
	for range 50 {
		tt.Frame()
		if _, ok := src.setups["claude"]; ok && tt.HasText("Done") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := src.setups["claude"].Mode; got != "direct" {
		t.Errorf("claude set up %q", got)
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
			f, err := os.Create(filepath.Join(dir, "native-"+tc.name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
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

// extraShots are states beyond a page's first look: dialogs, editors.
var extraShots = []shotCase{
	{name: "quotas-add-light", path: "/quotas?add=1", lang: "en", w: 1440, h: 900},
	{name: "routing-tiers-light", path: "/routing", lang: "en", w: 1440, h: 900, do: func(t *testing.T, a *nui.App, tt *ui.Tester) {
		if err := tt.Click("Difficulty group"); err != nil {
			t.Fatal(err)
		}
	}},
	{name: "agents-defaults-light", path: "/agents", lang: "en", w: 1440, h: 900, do: click("Defaults")},
	{name: "agents-setup-dark", path: "/agents", lang: "en", dark: true, w: 1440, h: 900, do: click("Set up")},
	{name: "agents-setup-done-zh", path: "/agents", lang: "zh", w: 1080, h: 800, do: click("设置|应用")},
	{name: "agents-devices-light", path: "/agents?view=devices", lang: "en", w: 1440, h: 900},
	{name: "agents-devices-phone-zh", path: "/agents?view=devices", lang: "zh", dark: true, phone: true, w: 402, h: 874},
	{name: "devices-pair-light", path: "/devices", lang: "en", w: 1440, h: 1000, do: click("Pair a device")},
	{name: "devices-ssh-dark", path: "/devices?add=ssh", lang: "en", dark: true, w: 1440, h: 900, do: func(t *testing.T, a *nui.App, tt *ui.Tester) {
		tt.Type("dev@tiny-box")
		settle(tt)
		click("Add")(t, a, tt)
	}},
	{name: "devices-invite-zh", path: "/devices?add=invite", lang: "zh", w: 1080, h: 800},
	{name: "devices-ssh-form-zh", path: "/devices?add=ssh", lang: "zh", w: 1080, h: 800},
	{name: "library-import-light", path: "/library", lang: "en", w: 1440, h: 900, do: click("Import")},
	{name: "library-plan-dark", path: "/library", lang: "en", dark: true, w: 1440, h: 900, do: click("Import|Agents|Preview|Details")},
	{name: "library-skills-zh", path: "/library", lang: "zh", w: 1080, h: 800, do: click("导入|技能|Git")},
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

// The Devices view of the agent programs: every machine that runs agents
// against every program, and an install on a chosen node.
func TestAgentsDevicesMatrix(t *testing.T) {
	nui.SetLang("en")
	a, src := newResApp(t, "/agents?view=devices", nui.Platform{})
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	settle(tt)
	// Machines as columns, the version where installed, the offline
	// machine unknown, Install where a machine lacks a program.
	for _, s := range []string{"Programs", "Studio Mac", "build-server", "gpu-workstation", "The Hub", "offline", "2.0.41", "0.61.2", "1.0.92", "Unknown", "Install", "Qwen Code"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	if tt.HasText("Set up") || tt.HasText("Quota pool") {
		t.Errorf("the programs list shows under the matrix: %q", tt.Texts())
	}
	// The first Install is Antigravity on the build server (the Hub has it).
	has := func(dev, id string) bool {
		w, _ := src.Workspace(context.Background())
		for _, d := range w.Devices {
			if d.ID == dev {
				for _, x := range d.Installs {
					if x.ID == id {
						return x.Installed
					}
				}
			}
		}
		return false
	}
	if has("build", "antigravity") {
		t.Fatal("the sample's build server has Antigravity already")
	}
	if err := tt.Click("Install"); err != nil {
		t.Fatal(err)
	}
	for range 400 {
		tt.Frame()
		if has("build", "antigravity") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !has("build", "antigravity") {
		t.Fatalf("not installed on the build server: %q", tt.Texts())
	}
	settle(tt)
	if !tt.HasText("1.0.0") {
		t.Errorf("the new version does not show: %q", tt.Texts())
	}
	if tt.HasText("Through the quota pool") {
		t.Error("an install on a node opens the Hub's setup")
	}
	// Back to the programs.
	if err := tt.Click("Programs"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.HasText("Set up") || tt.HasText("Unknown") {
		t.Errorf("programs view: %q", tt.Texts())
	}
}

// A phone reads the same as a list per machine, with nothing to install.
func TestAgentsDevicesPhone(t *testing.T) {
	nui.SetLang("en")
	a, _ := newResApp(t, "/agents?view=devices", nui.Platform{Phone: true})
	tt := ui.NewTester(a.PhoneView("/agents?view=devices"), 402, 874)
	tt.Frame()
	settle(tt)
	for _, s := range []string{"Studio Mac · This machine · The Hub", "build-server · Ubuntu 26.04", "gpu-workstation · offline", "Offline: what it has installed is unknown.", "0.61.2", "Not installed"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	if tt.HasText("Install") {
		t.Errorf("a phone offers to install: %q", tt.Texts())
	}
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
