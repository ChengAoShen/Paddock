// Paddock-web is the native UI on the sample workspace, without the shell:
// the website's demo in a browser (WebAssembly, drawn with WebGL 2), and a
// quick way to see the native views on a desktop.
//
//	go run ./cmd/paddock-web                    # a window on this desktop
//	GOOS=js GOARCH=wasm go build -o web/app.wasm ./cmd/paddock-web
//
// The page that loads it is cmd/paddock-web/web/index.html (with Go's
// wasm_exec.js beside it); build.sh builds the website's copy (site/demo).
// The website's contract: ?lang=zh or ?lang=en, &phone for a phone's
// layout (a tab's view, the website draws the tab bar), and the route in
// the fragment (#/board?view=graph, #/session/a-lead), followed when the
// website changes it.
package main

import (
	"log"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	_ "paddock/app/nui/pages/all"
)

func main() {
	lang := pageLanguage()
	client.SetLanguage(lang, lang != "zh")
	start := hashRoute()
	if start == "" {
		start = "/home" // the Overview in its default layout, on sample data
	}
	phone := queryPhone()
	// The demo shows the Secretary Bot on, with its sample conversation
	// (the app's own is off until the person turns it on).
	mock := sample.New(true)
	mock.SetSecretary(true)
	b := nui.NewSourceBackend(mock, nui.Platform{
		Browser: runtime.GOOS == "js", Phone: phone, Sample: true, ShellVersion: "web", SystemLanguage: lang,
		// the phone frame on the website: the page says it is a demo
		NoSampleChip: phone,
	})
	// ?theme=light|dark picks the appearance (the README's screenshots);
	// without it the demo follows the system's.
	if t := queryTheme(); t == "light" || t == "dark" {
		st := b.Settings()
		st.Theme = t
		b.SaveSettings(st)
	}
	a := nui.New(b, nui.Options{Start: start})
	// A phone's tab has a router of its own: a new route is a new view.
	route := ui.NewSignal(start)
	page := func() {
		if phone {
			phoneAt(a, route)
		} else {
			a.View()
		}
		drawn()
	}
	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title: "Paddock", Width: 1440, Height: 900, MinWidth: 900, MinHeight: 600,
			TitleBarStyle: mygo.TitleBarHiddenInset, TitleBarHeight: nui.BarH,
			Transparent: true, Vibrancy: mygo.VibrancyUnderWindow,
			Content: ui.View(page),
		})
		a.Attach(win.Update)
		onHashChange(func(r string) {
			win.Update(func() {
				if phone {
					route.Set(r)
				} else {
					a.Go(r)
				}
			})
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// phoneAt is the phone's view of the route.
func phoneAt(a *nui.App, route *ui.Signal[string]) {
	ui.DynamicOn(route.Get, func(r string) {
		view := a.PhoneView(r)
		a.TabChosen(r)
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(view)
	})
}

// pageLanguage is the language the page asks for (?lang=), else the
// system's.
func pageLanguage() string {
	l := strings.ToLower(queryLang())
	if l == "" {
		l = strings.ToLower(mygo.App.Locale())
	}
	if strings.HasPrefix(l, "zh") {
		return "zh"
	}
	return "en"
}
