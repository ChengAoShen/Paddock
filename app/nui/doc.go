// Package nui is Paddock's native UI: the pages of the web frontend
// (app/frontend/src) rewritten as MyGo native views (package
// github.com/egoist/mygo/ui), drawn on the GPU. The web pages are the
// visual spec: match them.
//
// It runs in three places, from the same code:
//
//   - the desktop window and the phone's tabs, with PADDOCK_UI=native
//     (app/nativeui.go implements Backend over the Paddock and Shell
//     services; the default stays the web pages until parity);
//   - a browser, compiled to WebAssembly over the sample workspace
//     (app/cmd/paddock-web, the website's demo);
//   - view tests, with ui.NewTester and Options.Sync.
//
// So nui imports nothing desktop-only: no package main, no pty, no
// net/http servers; `GOOS=js GOARCH=wasm go build ./nui/...` must pass.
//
// # Layout
//
//	nui/            the App, the frame, the theme, the widgets, T, icons
//	  backend.go    Backend (data, settings, events) and the shell's optional abilities
//	  app.go        App: the workspace, Load, Do, settings, the language
//	  page.go       PageDef, Register, Page (what a page builds with)
//	  frame.go      the desktop frame: top bar, stage, toasts (nav.go: the sidebar)
//	  phone.go      a phone tab's view
//	  theme.go      Tokens (theme.css), radii, spacing, type sizes
//	  widgets.go    Glass, Card, CardList, PageHead, GroupHead, SettingRow, Btn,
//	                IconBtn, Seg, Dropdown, Toggle, Status, StatusDot, Pill, Badge,
//	                Count, Chip, Empty, Loading, ErrorText
//	  icons.go      Icon, IconFill (Material Symbols by the pages' names), Logo, Mark
//	  i18n.go       T, AgentdText; zh_gen.go is generated, zh_native.go by hand
//	  format.go     Ago, AgoText
//	nui/pages/<page>/   one package per page, registered in init
//	nui/pages/all/      imports every page (add yours there)
//	nui/internal/gen/   `go generate ./nui`: strings and icons from the frontend
//
// # Writing a page
//
// A page is a package under nui/pages that registers itself; see
// nui/pages/settings, the reference page, for every pattern:
//
//	package quotas
//
//	func init() {
//		nui.Register(nui.PageDef{Head: "quotas", Title: "Subscriptions & quotas", View: view})
//	}
//
//	func view(c *ui.Context, p *nui.Page) {
//		k := nui.Tok(c)
//		w := p.Workspace()
//		nui.PageHead(c, nui.T("Subscriptions & quotas"), "", nil)
//		if w == nil {
//			nui.Loading(c)
//			return
//		}
//		nui.CardList(c, func() {
//			for _, acc := range w.Accounts {
//				ui.Row(c.Key(acc.ID)).Padding(10, 14).Gap(10).Children(func() {
//					nui.Logo(c, acc.Icon, acc.Provider, 18)
//					ui.Text(c, acc.Label).Grow(1).TextColor(k.Text)
//					nui.Pill(c, nui.T("Running"), nui.ToneOK)
//				})
//			}
//		})
//	}
//
// The frame routes /<Head> and /<Head>/<rest> to it (p.Rest, p.Query),
// puts it in one glass panel that scrolls unless OwnStage, and shows its
// title in the breadcrumb. Go elsewhere with p.Go("/session/"+id).
//
// Rules of thumb:
//
//   - Read the workspace with p.Workspace(); it refreshes on its own on
//     the change events (no polling). Read anything else with nui.Load
//     and a key ("session:<id>" keys refresh on that session's changes,
//     others on the workspace's). Act with p.App.Do; errors become toasts.
//   - State of the page itself (a form, a busy flag, a selection) goes in
//     a struct held by ui.Local on the page's root element, or in a field
//     of a package-level struct when it must outlive the page.
//   - Every user-facing string goes through nui.T with the web pages'
//     English, so their Chinese (zh.ts) applies; TestStringsHaveChinese
//     checks the literals. Strings only native views have go in
//     zh_native.go.
//   - Colors, radii, spacing and type sizes come from nui.Tok(c) and the
//     constants of theme.go, never literals; the web's CSS class names
//     are noted beside each widget to find the counterpart.
//   - Key the rows of a loop: ui.Row(c.Key(item.ID)).
//   - Long lists: ui.List (virtualized) instead of a loop in a Scroll.
//   - Optional shell abilities are type assertions on p.App.Backend()
//     (nui.Terminals, nui.PageUpdates, nui.FileURLs …): hide what is
//     missing, as the browser build has none of them.
//   - A web page inside a native page (an HTML deliverable, a dev
//     preview): ui.WebView(c, v) with a *mygo.WebView made once by
//     win.NewWebView(mygo.WebViewOptions{URL: …}), the URL from
//     nui.FileURLs; on the desktop only (the Backend would offer the
//     window through a new optional interface, kept out of nui so that
//     it builds for wasm).
//   - Test with ui.NewTester over nui.NewSourceBackend(client.NewMock(false))
//     and nui.Options{Sync: true} (nui_test.go); NUI_SHOTS=<dir> go test
//     ./nui -run TestShots renders PNGs to compare with the web.
package nui
