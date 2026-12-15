package settings_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
	_ "paddock/app/nui/pages/settings"
	"paddock/internal/netproxy"
)

func settingsApp(t *testing.T, lang string, w, h int) (*nui.App, *ui.Tester) {
	t.Helper()
	return settingsAt(t, "/settings", lang, w, h)
}

// settingsAt is settingsApp opened at path (a category: ?section=).
func settingsAt(t *testing.T, path, lang string, w, h int) (*nui.App, *ui.Tester) {
	t.Helper()
	nui.SetLang(lang)
	client.SetLanguage(lang, lang == "en")
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false; nui.SetLang("en") })
	b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(keepSource{b}, nui.Options{Start: path, Sync: true})
	t.Cleanup(a.Close)
	a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
	tt := ui.NewTester(a.View, w, h)
	tt.Frame()
	tt.Frame()
	return a, tt
}

// keepSource keeps the settings as given (the sample's would put the
// source back to the sample), so a test can be a machine joined to a Hub.
type keepSource struct{ *nui.SourceBackend }

func (keepSource) SaveSettings(s nui.Settings) (nui.Settings, error) { return s, nil }

// proxyHome is a fresh setting with no proxy in the environment or the
// system.
func proxyHome(t *testing.T) string {
	home := t.TempDir()
	for _, n := range netproxy.Names {
		t.Setenv(n, "")
	}
	netproxy.SetHome(home)
	netproxy.UseSystem(func(*url.URL) *url.URL { return nil })
	targets := netproxy.Targets
	t.Cleanup(func() { netproxy.SetHome(""); netproxy.UseSystem(nil); netproxy.Targets = targets })
	return home
}

// A custom proxy is typed, saved (its password then hidden), tested
// through, and None keeps its address for the next time.
func TestNetworkProxy(t *testing.T) {
	home := proxyHome(t)
	px := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "via proxy") // a plain-HTTP proxy that answers itself
	}))
	defer px.Close()
	// a name only the proxy answers for, and a port where nothing listens
	netproxy.Targets = []string{"http://vendor.test/", "http://127.0.0.1:1/"}

	_, tt := settingsAt(t, "/settings?section=network", "en", 1100, 1800)
	for _, s := range []string{"Network", "Network proxy", "Following the system: no proxy", "Follow the system", "None", "Custom", "Test"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q: %q", s, tt.Texts())
		}
	}
	if err := tt.Click("Custom"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	r, ok := tt.Find("Address")
	if !ok {
		t.Fatalf("no address field: %q", tt.Texts())
	}
	tt.ClickAt(r.X+r.W+80, r.Y+r.H/2) // the field after its label
	host := strings.TrimPrefix(px.URL, "http://")
	tt.Type("http://me:s3cret@" + host)
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	s, err := netproxy.Load(home)
	if err != nil || s.Mode != netproxy.ModeCustom || s.URL != "http://me:s3cret@"+host {
		t.Fatalf("saved %+v %v", s, err)
	}
	if !tt.HasText("Using http://me:****@" + host) {
		t.Fatalf("status: %q", tt.Texts())
	}
	for _, x := range tt.Texts() {
		if strings.Contains(x, "s3cret") {
			t.Fatalf("the password is shown: %q", x)
		}
	}

	if err := tt.Click("Test"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200 && !tt.HasText("127.0.0.1:1: The connection was refused"); i++ {
		tt.Frame()
	}
	found := false
	for _, x := range tt.Texts() {
		found = found || strings.HasPrefix(x, "vendor.test: reachable · ")
	}
	if !found || !tt.HasText("127.0.0.1:1: The connection was refused") {
		t.Fatalf("test results: %q", tt.Texts())
	}
	shot(t, tt, "proxy-custom-en-1100")

	if err := tt.Click("None"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if s, _ := netproxy.Load(home); s.Mode != netproxy.ModeOff || s.URL == "" {
		t.Fatalf("none: %+v", s)
	}
	if !tt.HasText("No proxy") || tt.HasText("Address") {
		t.Fatalf("none: %q", tt.Texts())
	}
}

// In Chinese, wide and narrow; a machine joined to a Hub says whose proxy
// this is.
func TestNetworkProxyZh(t *testing.T) {
	home := proxyHome(t)
	// A proxy that is not there: port 1 refuses. A port freed by closing a
	// listener could be taken by another test's server meanwhile, which
	// then answers as a proxy that refuses the password.
	addr := "127.0.0.1:1"
	netproxy.Targets = []string{"http://vendor.test/"}
	if err := netproxy.Save(home, netproxy.Setting{Mode: netproxy.ModeCustom, URL: "socks5://me:pw@" + addr, NoProxy: []string{"*.corp.example", "10.0.0.0/8"}}); err != nil {
		t.Fatal(err)
	}
	for _, w := range []int{1100, 520} {
		a, tt := settingsAt(t, "/settings?section=network", "zh", w, 2000)
		for _, s := range []string{"网络代理", "跟随系统", "不使用", "自定义", "不走代理的地址", "正在用 socks5://me:****@" + addr, "测试连接",
			"Claude Code 不支持 SOCKS 代理：要用 Claude 请填 http:// 地址。"} {
			if !tt.HasText(s) {
				t.Fatalf("%d: no %q: %q", w, s, tt.Texts())
			}
		}
		a.SaveSettings(func(s *nui.Settings) { s.Source = "hub" })
		if err := tt.Click("测试"); err != nil {
			t.Fatal(err)
		}
		tt.Frame() // the test ran on the click (Options.Sync)
		if !tt.HasText("这里设的是本机的代理；Hub 的代理在 Hub 上设置。") || !tt.HasText("vendor.test：连不上代理") {
			t.Fatalf("no device line or test result: %q", tt.Texts())
		}
		shot(t, tt, "proxy-zh-"+strconv.Itoa(w))
	}
	// Follow the system, which has none here.
	if err := netproxy.Save(home, netproxy.Setting{Mode: netproxy.ModeSystem}); err != nil {
		t.Fatal(err)
	}
	_, tt := settingsAt(t, "/settings?section=network", "zh", 1100, 2000)
	if !tt.HasText("跟随系统：没有代理") || tt.HasText("地址") {
		t.Fatalf("system: %q", tt.Texts())
	}
	shot(t, tt, "proxy-zh-system-1100")
}

// shot writes the tester's picture to $PROXY_SHOTS/<name>.png when set,
// cut at the Network section's end.
func shot(t *testing.T, tt *ui.Tester, name string) {
	dir := os.Getenv("PROXY_SHOTS")
	if dir == "" {
		return
	}
	nuitest.SavePNG(t, filepath.Join(dir, name+".png"), tt.Image())
}
