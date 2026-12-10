// Package nui is Paddock's UI: MyGo native views (package
// github.com/egoist/mygo/ui), drawn on the GPU. It replaced the web pages
// (a Preact frontend in a web view, removed; package comments that name
// frontend/src files point at its history in git). A web view shows only
// what is itself a web page: HTML deliverables and dev previews.
//
// It runs in three places, from the same code:
//
//   - the desktop window and the phone's tabs (app/nativeui*.go
//     implement Backend over the data source and the shell);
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
//	  icons.go      Icon, IconFill (Material Symbols by name, icons_gen.go), Logo, Mark
//	  i18n.go       T, AgentdText; the Chinese in zh_gen.go and zh_native*.go
//	  format.go     Ago, AgoText
//	  scrollx.go    ScrollX, Sideways: what scrolls sideways; SidewaysCode:
//	                Markdown's code blocks and tables
//	  scrollaxis.go one axis per scroll gesture: Vertical (scroll views),
//	                Leftover (the window keeps a swipe from going back)
//	nui/pages/<page>/   one package per page, registered in init
//	nui/pages/all/      imports every page (add yours there)
//
// # Writing a page
//
// A page is a package under nui/pages that registers itself; see
// nui/pages/settings, the reference page, for every pattern:
//
//	package quotas
//
//	func init() {
//		nui.Register(nui.PageDef{Head: "quotas", Title: "Subscriptions", View: view})
//	}
//
//	func view(c *ui.Context, p *nui.Page) {
//		k := nui.Tok(c)
//		w := p.Workspace()
//		nui.PageHead(c, nui.T("Subscriptions"), "", nil)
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
//   - Every user-facing string goes through nui.T in English, with its
//     Chinese in zh_gen.go or zh_native*.go; TestStringsHaveChinese
//     checks the literals.
//   - Colors, radii, spacing and type sizes come from nui.Tok(c) and the
//     constants of theme.go, never literals; the web's CSS class names
//     are noted beside each widget to find the counterpart.
//   - Key the rows of a loop: ui.Row(c.Key(item.ID)).
//   - Long lists: ui.List (virtualized) instead of a loop in a Scroll.
//   - Optional shell abilities are type assertions on p.App.Backend()
//     (nui.Terminals, nui.WebViews, nui.FileURLs …): hide what is
//     missing, as the browser build has none of them.
//   - A web page inside a native page (an HTML deliverable, a dev
//     preview): the Backend's nui.WebViews makes the web view (a WebPane,
//     shown with ui.WebView) for a URL from nui.FileURLs; desktop only,
//     kept behind the interface so that nui builds for wasm.
//   - Test with ui.NewTester over nui.NewSourceBackend(client.NewMock(false))
//     and nui.Options{Sync: true} (nui_test.go); NUI_SHOTS=<dir> go test
//     ./nui -run TestShots renders PNGs.
package nui
