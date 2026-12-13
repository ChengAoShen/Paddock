package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image/color"
	"image/png"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/camera"
	"github.com/egoist/mygo/plugins/imagepicker"
	"github.com/egoist/mygo/plugins/permissionflow"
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

	mu      sync.Mutex
	token   string
	cam     *camera.Camera
	scanWin *mygo.Window
	scanned string
	scanErr string
	scanFix bool // the camera is turned off: Settings can turn it on
	// scanAsked: the scanner asked for the camera; scanAsking: the prompt is up.
	scanAsked, scanAsking bool
}

var phone *phoneShell

// tabs of the phone: the system's tab bar (UIKit's Liquid Glass bar on
// iOS, Material's bottom navigation on Android), each tab a window of the
// native UI with a router of its own.
// Five (SPEC §9): Overview · Board · Conversations · Plan · Me; Quotas,
// Routing, the other resources, Deliverables and Settings are under Me.
var phoneTabs = []struct{ title, symbol, route string }{
	{"Overview", "square.grid.2x2", "/home"},
	{"Board", "point.3.connected.trianglepath.dotted", "/board"},
	{"Conversations", "bubble.left.and.bubble.right", "/sessions"},
	{"Plan", "calendar", "/plan"},
	{"Me", "person.crop.circle", "/me"},
}

// The tabs a push or a pairing opens.
const (
	tabOverview = iota
	tabBoard
	tabConversations
	tabPlan
	tabMe
)

// tabTitles are the tabs' names in Chinese.
var tabTitles = map[string]string{"Overview": "总览", "Board": "看板", "Conversations": "对话", "Plan": "计划", "Me": "我的"}

func startPhone() {
	p := &phoneShell{}
	phone = p
	// In the background the Hub is read much less often (pushes tell of
	// approvals); back in front it is read at once.
	mygo.App.OnDidResignActive(func() { client.SetForeground(false) })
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
	for i, tab := range phoneTabs {
		route := tab.route
		if i == 0 {
			route = first
		}
		title := tr(tab.title, tabTitles[tab.title])
		// The system's bar at the top has the page's title and the back
		// button, and the buttons the page puts at its end.
		var w *mygo.Window
		var barMu sync.Mutex
		var barItems []mygo.BarItem
		setBar := func(actions []nui.BarAction) {
			items := make([]mygo.BarItem, len(actions))
			for i, b := range actions {
				click := b.Click
				items[i] = mygo.BarItem{Title: b.Title, Symbol: b.Symbol, Icon: tabIconPNG(b.Symbol),
					OnClick: func() { w.Update(click) }}
			}
			barMu.Lock()
			barItems = items
			barMu.Unlock()
			// Told while a frame builds: the bar takes the last ones after it.
			go func() {
				barMu.Lock()
				defer barMu.Unlock()
				mygo.SetBarItems(w, barItems...)
			}()
		}
		w = mygo.NewWindow(mygo.WindowOptions{Title: title, Hidden: true,
			BackgroundColor: "light-dark(#f5f5f7, #1c1c1e)", Content: ui.View(a.PhoneViewBar(route, setBar))})
		if i == 0 {
			first := w
			a.Attach(func(fn func()) {
				first.Update(func() {
					fn()
					for _, o := range p.wins {
						o.Invalidate()
					}
				})
			})
		}
		p.wins = append(p.wins, w)
		items = append(items, mygo.TabItem{Title: title, Symbol: tab.symbol, Icon: tabIconPNG(tab.symbol), Window: w})
	}
	tabs, err := mygo.NewTabs(items...)
	if err != nil {
		log.Printf("tabs: %v", err)
		p.wins[0].Show()
	}
	p.tabs = tabs
	if tabs != nil {
		// A tab shown again draws anew: what changed while it was hidden
		// (an approval that came in) was built but not shown.
		tabs.OnSelect(func(i int) {
			if i >= 0 && i < len(p.wins) {
				p.wins[i].Invalidate()
			}
		})
	}
	data.onChange = func() { p.updateBadge() }
	shell.onTerminal = nil
	nui.PickFiles = phonePick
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

// phonePick is the composer's pickers on a phone: Add photos opens the
// photo library (the system's picker, which asks for no permission), not
// the Files app; Attach files opens Files.
func phonePick(images bool) ([]string, error) {
	if images {
		return imagepicker.Pick(context.Background(), imagepicker.Options{Kind: imagepicker.Images, Limit: -1})
	}
	return mygo.Dialog.Open(mygo.OpenDialogOptions{Multiple: true})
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
	if p == nil || p.scanWin == nil || p.cam != nil {
		return
	}
	win := p.scanWin
	go func() {
		st, err := permissionflow.Check(permissionflow.Camera)
		if err != nil || st != permissionflow.Granted {
			return
		}
		win.Update(func() {
			if p.scanWin != win || p.cam != nil {
				return
			}
			p.scanErr = ""
			p.scanFix = false
			p.scanAsking = false
			win.Invalidate()
		})
	}()
}

// updateBadge shows the number of Attention items that need the person
// (client.NeedsYouCount) on the Board tab, where they are triaged.
func (p *phoneShell) updateBadge() {
	if p.tabs == nil {
		return
	}
	n := 0
	if w := data.cached(); w != nil {
		if len(w.Attention) > 0 {
			n = client.NeedsYouCount(w.Attention)
		} else {
			n = len(w.Approvals)
		}
	}
	label := ""
	if n > 0 {
		label = itoa(n)
	}
	p.tabs.SetBadge(0, label)
}

// setInboxBadge shows how many sessions need the person on the
// Conversations tab, where the inbox is.
func (p *phoneShell) setInboxBadge(n int) {
	if p.tabs == nil {
		return
	}
	label := ""
	if n > 0 {
		label = itoa(n)
	}
	p.tabs.SetBadge(1, label)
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
		if tab := pushTab(data); tab >= 0 && p.tabs != nil {
			p.tabs.Select(tab)
		}
	})
	if _, err := push.Register(context.Background()); err != nil {
		log.Printf("push: %v", err)
	}
}

// pushTab is the tab a tapped push opens, by the kind it carries (the
// Hub's push says "kind": approvals are answered on the Board, a finished
// turn, an error or a message waits in the Conversations inbox, a
// subscription's limit is on the Subscriptions tab). A push without a kind, from
// an older Hub, is read for its word; -1 opens nothing.
func pushTab(data []byte) int {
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
	case "approvals":
		return tabBoard
	case "done", "errors", "mentions":
		return tabConversations
	case "quota":
		// Quotas live under Me (SPEC §9).
		return tabMe
	}
	return -1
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
// says so and lands on the Overview, which is now the Hub's.
func (p *phoneShell) paired(hub string) {
	a := nuiApp
	if a == nil {
		return
	}
	a.Update(func() {
		a.Toast(nui.T("Paired with {0}", hub))
		if p.tabs != nil {
			p.tabs.Select(tabOverview)
		}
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

// pasteLink leads to the field where a pairing link is pasted: Me.
func (p *phoneShell) pasteLink() {
	nui.RequestPairPaste()
	if p.tabs != nil {
		p.tabs.Select(tabMe)
	}
}

type errorString string

func (e errorString) Error() string { return string(e) }

func (p *phoneShell) openScanner() {
	var win *mygo.Window
	view := func(c *ui.Context) {
		t := c.Theme()
		ui.Column(c).Fill().Background(ui.RGB(0, 0, 0)).Children(func() {
			if p.cam == nil && p.scanErr == "" {
				st, err := permissionflow.Check(permissionflow.Camera)
				if err == nil && st == permissionflow.NotDetermined && !p.scanAsked {
					// Ask here, not in the camera's own prompt: this one
					// reports the answer, so a refusal shows its message
					// instead of a black preview.
					p.scanAsked, p.scanAsking = true, true
					go func() {
						_, _ = permissionflow.Request(context.Background(), permissionflow.Camera)
						win.Update(func() { p.scanAsking = false })
					}()
				}
				if p.scanAsking {
					return
				}
				if err == nil && st == permissionflow.Denied {
					p.scanErr = tr("Camera is off for Paddock. Turn it on in Settings to scan.", "Paddock 没有相机权限。请在设置里打开后再扫码。")
					p.scanFix = true
				}
			}
			if p.cam == nil && p.scanErr == "" {
				cam, err := camera.New(win, camera.Options{OnCode: func(code camera.Code) {
					win.Update(func() {
						if p.scanned == code.Text {
							return
						}
						p.scanned = code.Text
						mygo.Haptics.Success()
						win.Close()
						go func() {
							p.pairScanned(code.Text)
							p.mu.Lock()
							p.scanned = ""
							p.mu.Unlock()
						}()
					})
				}})
				if err != nil {
					log.Printf("camera: %v", err)
					p.scanErr = tr("The camera did not start. Paste the pairing link instead.", "相机没有启动。请改为粘贴配对链接。")
				} else {
					p.cam = cam
				}
			}
			ui.Box(c).Grow(1).FillWidth().Children(func() {
				if p.cam != nil {
					ui.WebView(c, p.cam).Fill()
				}
				ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().PassThrough().Children(func() {
					ui.Box(c).Size(240, 240).Radius(28).Border(3, ui.RGBA(255, 255, 255, 0.9))
				})
			})
			ui.Column(c).Padding(20).Gap(8).Background(ui.RGB(0, 0, 0)).Children(func() {
				ui.Text(c, tr("Scan the code your Hub shows", "扫描 Hub 显示的二维码")).FontSize(17).Bold().TextColor(ui.RGB(255, 255, 255))
				msg := tr("On the Hub's machine open Devices › Phones. The code exchanges keys; nothing goes through an account.",
					"在 Hub 所在的机器上打开 设备 › 手机。二维码只用来交换密钥，不经过任何账号。")
				if p.scanErr != "" {
					msg = p.scanErr
				}
				ui.Text(c, msg).FontSize(13).TextColor(ui.RGBA(255, 255, 255, 0.7))
				if p.scanErr != "" {
					if p.scanFix && ui.Button(c, tr("Open Settings", "打开设置")).Clicked() {
						go func() { _ = permissionflow.OpenSettings(permissionflow.Camera) }()
					}
					if ui.Button(c, tr("Paste a link instead", "改为粘贴链接")).Clicked() {
						win.Close()
						p.pasteLink()
					}
				}
				if ui.Button(c, tr("Cancel", "取消")).Clicked() {
					win.Close()
				}
			})
			_ = t
		})
	}
	win = mygo.NewWindow(mygo.WindowOptions{Title: tr("Pair with a Hub", "与 Hub 配对"), Hidden: true, HideTabsWhenPushed: true, Content: ui.View(view)})
	p.scanWin = win
	win.OnClosed(func() {
		if p.scanWin == win {
			p.scanWin = nil
		}
		if p.cam != nil {
			p.cam.Destroy()
			p.cam = nil
		}
		p.scanErr, p.scanFix, p.scanAsked, p.scanAsking = "", false, false, false
	})
	// Over the tab it was opened from (the Board's card, onboarding, Me):
	// pushed on another tab's window it showed nowhere.
	parent := p.wins[len(p.wins)-1]
	if p.tabs != nil {
		if i := p.tabs.Selected(); i >= 0 && i < len(p.wins) {
			parent = p.wins[i]
		}
	}
	parent.Push(win)
}

// tabIconPNG is Android's tab icon: a line icon drawn as a 72×72
// template PNG.
func tabIconPNG(symbol string) []byte {
	svg := shellicons.Glyph(symbol)
	if svg == nil {
		return nil
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, svg.Image(72, 72, color.Black))
	return buf.Bytes()
}
