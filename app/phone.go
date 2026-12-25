package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image/color"
	"image/png"
	"log"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/camera"
	"github.com/egoist/mygo/plugins/imagepicker"
	"github.com/egoist/mygo/plugins/permissionflow"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	push "paddock/app/mobilepush"
	"paddock/app/navgesture"
	"paddock/app/nui"
	"paddock/app/shellicons"
	"paddock/internal/pairing"
)

type phoneShell struct {
	tabs *mygo.Tabs
	wins []*mygo.Window
	main *mygo.Window
	// tw is the tabs' windows as the App's changes build them.
	tw tabWindows
	// badges are the tabs' numbers, by id (nui.PhoneTabs).
	badges map[string]int

	mu    sync.Mutex
	token string
	scan  *scanner // the scanner open, if any (main thread)
}

var phone *phoneShell

// tabs of the phone: the system's tab bar (UIKit's Liquid Glass bar on
// iOS, Material's bottom navigation on Android), each tab a window of the
// native UI with a router of its own.
// Four (SPEC §9): Overview · Board · Reports · Me; the other pages are rows
// under Me. Their names and icons are the sidebar's (nui.NavPageOf): one
// table.
type phoneTab struct{ title, symbol, route string }

func phoneTabList() []phoneTab {
	var out []phoneTab
	for _, id := range nui.PhoneTabs {
		n := nui.NavPageOf(id)
		out = append(out, phoneTab{title: n.Title(true), symbol: n.Icon, route: n.Path})
	}
	return out
}

// The tabs a push or a pairing opens.
const (
	tabOverview = iota
	tabBoard    // what needs the person, and the conversations
	tabReports
	tabMe
)

func startPhone() {
	p := &phoneShell{}
	phone = p
	// In the background the Hub is not read (pushes tell of approvals and
	// turns ending); back in front it is read at once.
	// Away is a real background (Power.OnSuspend), not a short inactive
	// moment: on iOS a system alert (the notification prompt, Control
	// Center, a call banner) resigns active too, and streams must keep
	// going under it.
	client.StopWhenAway(true)
	mygo.Power.OnSuspend(func() { client.SetForeground(false) })
	mygo.Power.OnResume(func() { client.SetForeground(true) })
	mygo.App.OnDidBecomeActive(func() {
		client.SetForeground(true)
		p.refreshScannerPermission()
	})
	st := settings.get()
	// The first tab is the Overview; before onboarding it shows that.
	first := "/home"
	if !st.Onboarded {
		first = "/onboarding"
	}
	var items []mygo.TabItem
	a := newNativeApp(first)
	list := phoneTabList() // after newNativeApp: its language
	p.wins = make([]*mygo.Window, len(list))
	p.tw.wins = make([]tabWindow, len(list))
	routes := make([]string, len(list)) // each tab's as its view was made
	p.tw.chosen = func(i int) { a.TabChosen(routes[i]) }
	for i, tab := range list {
		route := tab.route
		if i == 0 {
			route = first
		}
		routes[i] = route
		title := tab.title
		// The system's bar at the top has the page's title and the back
		// button, and the buttons the page puts at its end.
		var w *mygo.Window
		bar := newLatest(func(items []mygo.BarItem) { mygo.SetBarItems(w, items...) })
		setBar := func(actions []nui.BarAction) {
			items := make([]mygo.BarItem, len(actions))
			for i, b := range actions {
				click := b.Click
				items[i] = mygo.BarItem{Title: b.Title, Symbol: b.Symbol, Icon: tabIconPNG(b.Symbol),
					OnClick: func() { w.Update(click) }}
			}
			bar.put(items)
		}
		w = mygo.NewWindow(mygo.WindowOptions{Title: title, Hidden: true,
			BackgroundColor: "light-dark(#f5f5f7, #1c1c1e)", Content: ui.View(a.PhoneViewTab(route, setBar, p.tw.isShown(i)))})
		p.wins[i] = w
		p.tw.wins[i] = w
		if i == 0 {
			a.Attach(p.tw.update)
		}
		items = append(items, mygo.TabItem{Title: title, Symbol: tab.symbol, Icon: tabIconPNG(tab.symbol), Window: w})
	}
	tabs, err := mygo.NewTabs(items...)
	if err != nil {
		log.Printf("tabs: %v", err)
		p.wins[0].Show()
	}
	p.tabs = tabs
	if tabs != nil {
		for id, n := range p.badges {
			p.setBadge(id, n)
		}
		// The bar's names follow the language when it changes.
		a.OnLanguage(func(string) {
			for i, tab := range phoneTabList() {
				tabs.SetTitle(i, tab.title)
			}
		})
		tabs.OnSelect(p.tw.show)
	}
	shell.onTerminal = nil
	nui.PickFiles = phonePick
	nui.CapturePhoto = phoneCapture
	// iOS 26: only the left edge goes back, not a swipe anywhere.
	navgesture.Apply()
	// Notifications are asked for once there is a Hub to notify about,
	// not on first launch (pair asks right after pairing).
	if hs, err := link.hubs().List(); err == nil && len(hs) > 0 {
		go p.registerPush()
	}
	if u := pendingPair; u != "" {
		pendingPair = ""
		go p.pairScanned(u)
	}
}

// phonePick is the composer's pickers on a phone: Photos opens the photo
// library (the system's picker, which asks for no permission), photos and
// videos, not the Files app; Files opens Files.
func phonePick(images bool) ([]string, error) {
	if images {
		return imagepicker.Pick(context.Background(), imagepicker.Options{Kind: imagepicker.Any, Limit: -1})
	}
	return mygo.Dialog.Open(mygo.OpenDialogOptions{Multiple: true})
}

// phoneCapture is the composer's Camera on a phone: a photo taken.
func phoneCapture() (string, error) {
	return imagepicker.Capture(context.Background())
}

// tabWindows are the phone's tab windows, one of them the tab shown: what
// changes runs in it (nui.App.Attach), and drawings that move by
// themselves stop in the others (nui.ViewShown).
type tabWindows struct {
	sel  atomic.Int32 // the tab shown
	wins []tabWindow
	// chosen tells the App which tab is shown (nui.App.TabChosen).
	chosen func(i int)
}

// tabWindow is what tabWindows does with a window (*mygo.Window).
type tabWindow interface {
	Update(func())
	Invalidate()
}

// update is the App's Update: fn runs on the main thread, in the window
// of the tab shown.
func (t *tabWindows) update(fn func()) { t.win(t.sel.Load()).Update(fn) }

// win is tab i's window, the first while the tabs are made.
func (t *tabWindows) win(i int32) tabWindow {
	if i >= 0 && int(i) < len(t.wins) && t.wins[i] != nil {
		return t.wins[i]
	}
	return t.wins[0]
}

// show is tab i being chosen, by the person (OnSelect) or by the app
// (selectTab), on the main thread. It paints once more: the drawings that
// stopped while it was hidden go on from there.
func (t *tabWindows) show(i int) {
	if i < 0 || i >= len(t.wins) || t.wins[i] == nil {
		return
	}
	t.sel.Store(int32(i))
	if t.chosen != nil {
		t.chosen(i)
	}
	t.wins[i].Invalidate()
}

// isShown is the check that tab i is the one shown, for its view's
// moving drawings (nui.ViewShown).
func (t *tabWindows) isShown(i int) func() bool {
	return func() bool { return t.sel.Load() == int32(i) }
}

// selectTab chooses tab i as the person would (Tabs.Select tells no
// OnSelect). Main thread.
func (p *phoneShell) selectTab(i int) {
	if p.tabs == nil {
		return
	}
	p.tabs.Select(i)
	p.tw.show(i)
}

// activeWindow returns the currently selected phone tab window.
func (p *phoneShell) activeWindow() *mygo.Window {
	if p == nil || len(p.wins) == 0 {
		return nil
	}
	if p.tabs != nil {
		if i := p.tabs.Selected(); i >= 0 && i < len(p.wins) {
			return p.wins[i]
		}
	}
	return p.wins[0]
}

// refreshScannerPermission re-checks camera permission when returning from
// system Settings so the open QR scanner starts immediately without reopening.
func (p *phoneShell) refreshScannerPermission() {
	sc := p.scan
	if sc == nil {
		return
	}
	go func() {
		if st, err := permissionflow.Check(permissionflow.Camera); err == nil && st == permissionflow.Granted {
			sc.win.Update(sc.start)
		}
	}()
}

// setBadge shows n on the tab id names (nui.PhoneTabs); none for 0.
func (p *phoneShell) setBadge(id string, n int) {
	i := slices.Index(nui.PhoneTabs, id)
	if p.badges == nil {
		p.badges = map[string]int{}
	}
	p.badges[id] = n // told before the tabs were up: startPhone shows it then
	if p.tabs == nil || i < 0 {
		return
	}
	label := ""
	if n > 0 {
		label = itoa(n)
	}
	p.tabs.SetBadge(i, label)
}

// open shows a page from outside the pages (a push, a link): in the tab it
// belongs to, over that tab's own page, which is the way back.
func (p *phoneShell) open(path string) {
	i := nui.PhoneTabOf(path)
	p.selectTab(i)
	if a := nuiApp; a != nil && path != phoneTabList()[i].route {
		a.Go(path)
	}
}

func itoa(n int) string {
	const digits = "0123456789"
	if n < 10 {
		return digits[n : n+1]
	}
	return itoa(n/10) + digits[n%10:n%10+1]
}

// registerPush asks for notifications and hands the token to the Hub
// link, which registers the token and a Hub-specific preview key.
// firebasePushConfig is public client configuration supplied by Android builds.
var firebasePushConfig string

func (p *phoneShell) registerPush() {
	if firebasePushConfig != "" {
		var firebase push.Firebase
		raw, err := base64.StdEncoding.DecodeString(firebasePushConfig)
		if err != nil || json.Unmarshal(raw, &firebase) != nil {
			log.Print("invalid Firebase push configuration")
		} else if err := push.Configure(context.Background(), firebase); err != nil {
			log.Printf("configure Firebase push: %v", err)
		}
	}
	push.OnToken(func(t string) {
		p.mu.Lock()
		p.token = t
		p.mu.Unlock()
		link.setPushToken(t)
	})
	push.OnOpened(func(data []byte) {
		if path := pushPath(data); path != "" && p.tabs != nil {
			p.tw.update(func() { p.open(path) })
		}
	})
	if _, err := push.Register(context.Background()); err != nil {
		log.Printf("push: %v", err)
	}
}

// pushPath is the page a tapped push opens, by the kind it carries (the
// Hub's push says "kind"): what needs an answer, a finished turn, an error
// or a message is on the Board; a subscription's limit is the quotas'
// page, under Me. A push without a kind, from an older Hub, is read for its
// word; "" opens nothing.
func pushPath(data []byte) string {
	var m struct {
		Kind string `json:"kind"`
	}
	_ = json.Unmarshal(data, &m)
	kind := m.Kind
	if kind == "" {
		s := string(data)
		for _, k := range []string{"approvals", "done", "errors", "quota", "mentions"} {
			if strings.Contains(s, `"`+k+`"`) {
				kind = k
			}
		}
		if kind == "" && strings.Contains(s, "approval") {
			kind = "approvals"
		}
	}
	switch kind {
	case "approvals", "done", "errors", "mentions":
		return "/board"
	case "quota":
		return "/quotas"
	}
	return ""
}

// ScanPairingCode opens the camera over the current tab to scan a Hub's
// pairing QR code: a code that pairs switches the source to the Hub, one
// that does not says why in a toast.
func (s *Shell) ScanPairingCode() error {
	if phone == nil {
		return errorString("scanning needs a phone's camera; on a desktop, enter the code")
	}
	phone.wins[0].Update(func() { phone.openScanner() })
	return nil
}

// paired is what a phone does once a scan or a pasted link paired: it
// says so and lands on the Overview, which is now the Hub's. Pairing ends
// the welcome too, wherever it was done (the Me tab while the welcome
// shows, a link from the Camera app): the welcome page leaves for the
// Overview once it sees Onboarded.
func (p *phoneShell) paired(hub string) {
	a := nuiApp
	if a == nil {
		return
	}
	a.Update(func() {
		if !a.Settings().Onboarded {
			a.SaveSettings(func(s *nui.Settings) { s.Onboarded = true })
		}
		p.selectTab(tabOverview) // before the toast, which shows in the tab chosen
		a.Toast(nui.T("Paired with {0}", hub))
	})
}

// pairWithCode pairs with a scanned code (a test replaces it).
var pairWithCode = func(ctx context.Context, code string) (string, error) {
	h, err := link.pair(ctx, code, true)
	if err != nil {
		return "", err
	}
	return h.Name, nil
}

// pairScanned pairs with a scanned code; a Hub it could not reach is
// offered again (Retry), with the same code, while that is still good.
func (p *phoneShell) pairScanned(code string) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	name, err := pairWithCode(ctx, code)
	if err == nil {
		p.paired(name)
		return
	}
	a := nuiApp
	if a == nil {
		return
	}
	hub := ""
	if off, perr := pairing.ParseOffer(code); perr == nil {
		hub = off.HubName
	}
	a.Update(func() { a.PairFailed(err, hub, func() { go p.pairScanned(code) }) })
}

// pendingPair is a pairing link the app was opened with before the phone's
// tabs were up; startPhone pairs with it.
var pendingPair string

// openPairLink pairs with a pairing link the system opened the app
// with: the Camera app's scan of a Hub's code, or a link tapped in a
// message. Other URLs are not its.
func openPairLink(u string) {
	if !strings.HasPrefix(u, "paddock://pair") && !pairing.IsShortOffer(u) {
		return
	}
	if phone == nil {
		pendingPair = u
		return
	}
	go phone.pairScanned(u)
}

// pasteLink leads to the field where a pairing link is pasted: the card on
// Me, or with a Hub paired already the devices' page under it.
func (p *phoneShell) pasteLink() {
	a := nuiApp
	if a == nil {
		return
	}
	at := "/me"
	if w := a.Workspace(); w != nil && w.Source == "hub" {
		at = "/devices"
	}
	p.open(at)
	a.RequestPairPaste()
}

type errorString string

func (e errorString) Error() string { return string(e) }

// scanner is the window that scans a Hub's pairing code. All of it runs
// on the main thread.
type scanner struct {
	p      *phoneShell
	win    *mygo.Window
	closed bool
	asked  bool // the scanner asked for the camera
	done   bool // a code was read
	cam    *ui.Signal[*camera.Camera]
	err    *ui.Signal[string]
	fix    *ui.Signal[bool] // the camera is turned off: Settings can turn it on
}

func (p *phoneShell) openScanner() {
	sc := &scanner{p: p, cam: ui.NewSignal[*camera.Camera](nil), err: ui.NewSignal(""), fix: ui.NewSignal(false)}
	sc.win = mygo.NewWindow(mygo.WindowOptions{Title: tr("Pair with a Hub", "与 Hub 配对"), Hidden: true, HideTabsWhenPushed: true, Content: ui.View(sc.view)})
	p.scan = sc
	sc.win.OnClosed(func() {
		sc.closed = true
		if p.scan == sc {
			p.scan = nil
		}
		if cam := sc.cam.Peek(); cam != nil {
			cam.Destroy()
		}
	})
	// Over the tab it was opened from (the Board's card, onboarding, Me):
	// pushed on another tab's window it showed nowhere.
	parent := p.wins[len(p.wins)-1]
	if p.tabs != nil {
		if i := p.tabs.Selected(); i >= 0 && i < len(p.wins) {
			parent = p.wins[i]
		}
	}
	parent.Push(sc.win)
	sc.win.Update(sc.start)
}

// start starts the camera, asking for it first, or says why it cannot.
func (sc *scanner) start() {
	if sc.closed || sc.cam.Peek() != nil {
		return
	}
	st, err := permissionflow.Check(permissionflow.Camera)
	if err == nil && st == permissionflow.NotDetermined && !sc.asked {
		// Ask here, not in the camera's own prompt: this one reports the
		// answer, so a refusal shows its message instead of a black
		// preview.
		sc.asked = true
		go func() {
			_, _ = permissionflow.Request(context.Background(), permissionflow.Camera)
			sc.win.Update(sc.start)
		}()
		return
	}
	if err == nil && st == permissionflow.Denied {
		sc.err.Set(tr("Camera is off for Paddock. Turn it on in Settings to scan.", "Paddock 没有相机权限。请在设置里打开后再扫码。"))
		sc.fix.Set(true)
		return
	}
	cam, err := camera.New(sc.win, camera.Options{OnCode: func(code camera.Code) { sc.win.Update(func() { sc.scanned(code.Text) }) }})
	if err != nil {
		log.Printf("camera: %v", err)
		sc.err.Set(tr("The camera did not start. Paste the pairing link instead.", "相机没有启动。请改为粘贴配对链接。"))
		return
	}
	sc.err.Set("")
	sc.fix.Set(false)
	sc.cam.Set(cam)
}

// scanned pairs with the first code read.
func (sc *scanner) scanned(code string) {
	if sc.done || sc.closed {
		return
	}
	sc.done = true
	mygo.Haptics.Success()
	sc.win.Close()
	go sc.p.pairScanned(code)
}

func (sc *scanner) view() {
	white := func(a float32) style.Attr { return style.TextColor(style.RGBA(255, 255, 255, a)) }
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.RGB(0, 0, 0))).Children(func() {
		ui.Box().Style(style.Grow(1), style.Width(style.Fill)).Children(func() {
			ui.DynamicOn(sc.cam.Get, func(cam *camera.Camera) {
				if cam != nil {
					ui.WebView(cam).Style(style.Width(style.Fill), style.Height(style.Fill))
				}
			})
			ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Align(style.Center), style.Justify(style.Center)).PassThrough(true).Children(func() {
				ui.Box().Style(style.Width(240), style.Height(240), style.Radius(28), style.BorderWidth(3), style.BorderColor(style.RGBA(255, 255, 255, 0.9)))
			})
		})
		ui.Column().Style(style.Padding(20), style.Gap(8), style.Background(style.RGB(0, 0, 0))).Children(func() {
			ui.Text(tr("Scan the code your Hub shows", "扫描 Hub 显示的二维码")).Style(style.FontSize(17), style.FontWeight(style.Bold), white(1))
			ui.Text(func() string {
				if e := sc.err.Get(); e != "" {
					return e
				}
				return tr("On the Hub's machine open Devices › Phones. The code exchanges keys; nothing goes through an account.",
					"在 Hub 所在的机器上打开 设备 › 手机。二维码只用来交换密钥，不经过任何账号。")
			}).Style(style.FontSize(13), white(.7))
			ui.Show(sc.fix.Get, func() {
				ui.Button(tr("Open Settings", "打开设置")).OnClick(func() { go func() { _ = permissionflow.OpenSettings(permissionflow.Camera) }() })
			})
			ui.Show(func() bool { return sc.err.Get() != "" }, func() {
				ui.Button(tr("Paste a link instead", "改为粘贴链接")).OnClick(func() {
					sc.win.Close()
					sc.p.pasteLink()
				})
			})
			ui.Button(tr("Cancel", "取消")).OnClick(func() { sc.win.Close() })
		})
	})
}

// tabIconPNG is Android's tab icon: a line icon drawn as a 72×72
// template PNG.
func tabIconPNG(symbol string) []byte {
	svg := nui.Glyph(symbol, "") // the sidebar's own glyph
	if svg == nil {
		svg = shellicons.Glyph(symbol)
	}
	if svg == nil {
		return nil
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, svg.Image(72, 72, color.Black))
	return buf.Bytes()
}
