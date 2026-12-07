package main

import (
	"bytes"
	"context"
	"image/color"
	"image/png"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/camera"
	"github.com/egoist/mygo/plugins/push"
	"github.com/egoist/mygo/ui"

	"paddock/app/shellicons"
)

// PairingResult is the outcome of scanning a Hub's QR code.
type PairingResult struct {
	Code  string      `json:"code"`
	Hub   *HubSummary `json:"hub,omitempty"`
	Error string      `json:"error,omitempty"`
}

// Paired tells the pages a pairing code was scanned.
var Paired = mygo.NewEvent[PairingResult]("paired")

// PushToken tells the pages the device's push token, for the Hub.
var PushToken = mygo.NewEvent[string]("push:token")

type phoneShell struct {
	tabs *mygo.Tabs
	wins []*mygo.Window
	main *mygo.Window

	mu      sync.Mutex
	token   string
	cam     *camera.Camera
	scanned string
	scanErr string
}

var phone *phoneShell

// tabs of the phone: the system's tab bar (UIKit's Liquid Glass bar on
// iOS, Material's bottom navigation on Android), each tab a page.
var phoneTabs = []struct{ title, symbol, route string }{
	{"Board", "square.grid.2x2", "/board"},
	{"Conversations", "bubble.left.and.bubble.right", "/sessions"},
	{"Quotas", "gauge.with.dots.needle.50percent", "/quotas"},
	{"Me", "person.crop.circle", "/me"},
}

// tabTitles are the tabs' names in Chinese.
var tabTitles = map[string]string{"Board": "看板", "Conversations": "对话", "Quotas": "额度", "Me": "我的"}

func startPhone() {
	p := &phoneShell{}
	phone = p
	first := "/board"
	if !settings.get().Onboarded {
		first = "/onboarding"
	}
	var items []mygo.TabItem
	if nativeUI() {
		newNativeApp(first)
	}
	for i, tab := range phoneTabs {
		route := tab.route
		if i == 0 {
			route = first
		}
		title := tr(tab.title, tabTitles[tab.title])
		o := mygo.WindowOptions{Title: title, URL: "/#" + route, Hidden: true,
			BackgroundColor: "light-dark(#f5f5f7, #1c1c1e)"}
		if nuiApp != nil {
			// Each tab's window shows the native UI, with a router of its
			// own (PADDOCK_UI=native).
			o.URL, o.Content = "", ui.View(nuiApp.PhoneView(route))
		}
		w := mygo.NewWindow(o)
		if nuiApp != nil && i == 0 {
			first := w
			nuiApp.Attach(func(fn func()) {
				first.Update(func() {
					fn()
					for _, o := range p.wins {
						o.Invalidate()
					}
				})
			})
		}
		onReload(func() {
			if pg := w.Page(); pg != nil {
				pg.Reload()
			}
		})
		p.wins = append(p.wins, w)
		items = append(items, mygo.TabItem{Title: title, Symbol: tab.symbol, Icon: tabIconPNG(tab.symbol), Window: w})
	}
	tabs, err := mygo.NewTabs(items...)
	if err != nil {
		log.Printf("tabs: %v", err)
		p.wins[0].Show()
	}
	p.tabs = tabs
	data.onChange = func() { p.updateBadge() }
	shell.onPalette = nil
	shell.onTerminal = nil
	// Notifications are asked for once there is a Hub to notify about,
	// not on first launch (pair asks right after pairing).
	if hs, err := link.hubs().List(); err == nil && len(hs) > 0 {
		go p.registerPush()
	}
}

// updateBadge shows the number of approvals (and questions) on the Board
// tab, where they are answered.
func (p *phoneShell) updateBadge() {
	if p.tabs == nil {
		return
	}
	n := 0
	if w := data.cached(); w != nil {
		n = len(w.Approvals)
	}
	label := ""
	if n > 0 {
		label = itoa(n)
	}
	p.tabs.SetBadge(0, label)
}

func itoa(n int) string {
	const digits = "0123456789"
	if n < 10 {
		return digits[n : n+1]
	}
	return itoa(n/10) + digits[n%10:n%10+1]
}

// registerPush asks for notifications and hands the token to the pages,
// which give it to the Hub at pairing; pushes say only "N approvals".
func (p *phoneShell) registerPush() {
	push.OnToken(func(t string) {
		p.mu.Lock()
		p.token = t
		p.mu.Unlock()
		link.setPushToken(t)
		PushToken.Broadcast(t)
	})
	push.OnOpened(func(data []byte) {
		if strings.Contains(string(data), "approval") && p.tabs != nil {
			p.tabs.Select(0) // approvals are answered on the Board
		}
	})
	if _, err := push.Register(context.Background()); err != nil {
		log.Printf("push: %v", err)
	}
}

// ScanPairingCode opens the camera over the current tab to scan a Hub's
// pairing QR code; the code arrives as the "paired" event.
func (s *Shell) ScanPairingCode() error {
	if phone == nil {
		return errorString("scanning needs a phone's camera; on a desktop, enter the code")
	}
	phone.wins[0].Update(func() { phone.openScanner() })
	return nil
}

type errorString string

func (e errorString) Error() string { return string(e) }

func (p *phoneShell) openScanner() {
	var win *mygo.Window
	view := func(c *ui.Context) {
		t := c.Theme()
		ui.Column(c).Fill().Background(ui.RGB(0, 0, 0)).Children(func() {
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
							ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
							defer cancel()
							res := PairingResult{Code: code.Text}
							hub, err := link.pair(ctx, code.Text)
							if err != nil {
								res.Error = err.Error()
							}
							res.Hub = hub
							Paired.Broadcast(res)
							p.mu.Lock()
							p.scanned = ""
							p.mu.Unlock()
						}()
					})
				}})
				if err != nil {
					p.scanErr = err.Error()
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
				ui.Text(c, "Scan the code your Hub shows").FontSize(17).Bold().TextColor(ui.RGB(255, 255, 255))
				msg := "On the Hub: Devices › Pair a phone. The code exchanges keys; nothing goes through an account."
				if p.scanErr != "" {
					msg = p.scanErr
				}
				ui.Text(c, msg).FontSize(13).TextColor(ui.RGBA(255, 255, 255, 0.7))
				if ui.Button(c, "Cancel").Clicked() {
					win.Close()
				}
			})
			_ = t
		})
	}
	win = mygo.NewWindow(mygo.WindowOptions{Title: "Pair with a Hub", Hidden: true, HideTabsWhenPushed: true, Content: ui.View(view)})
	win.OnClosed(func() {
		if p.cam != nil {
			p.cam.Destroy()
			p.cam = nil
		}
		p.scanErr = ""
	})
	parent := p.wins[len(p.wins)-1]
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

// ShowTab switches the phone's tab bar to tab i (0 Board, 1 Conversations,
// 2 Quotas, 3 Me), e.g. when a page links to another tab. False on a
// desktop or for a tab that does not exist.
func (s *Shell) ShowTab(i int) bool {
	if phone == nil || phone.tabs == nil || i < 0 || i >= len(phoneTabs) {
		return false
	}
	phone.wins[0].Update(func() { phone.tabs.Select(i) })
	return true
}
