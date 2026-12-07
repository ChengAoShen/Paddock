// Paddock-web is the native UI on the sample workspace, without the shell:
// the website's demo in a browser (WebAssembly, drawn with WebGL 2), and a
// quick way to see the native views on a desktop.
//
//	go run ./cmd/paddock-web                    # a window on this desktop
//	GOOS=js GOARCH=wasm go build -o web/app.wasm ./cmd/paddock-web
//
// The page that loads it is cmd/paddock-web/web/index.html (with Go's
// wasm_exec.js beside it). ?lang=zh or ?lang=en and #/settings work as on
// the web demo.
package main

import (
	"log"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	_ "paddock/app/nui/pages/all"
)

func main() {
	lang := pageLanguage()
	client.Language, client.EnglishRoles = lang, lang != "zh"
	b := nui.NewSourceBackend(client.NewMock(true), nui.Platform{
		Browser: runtime.GOOS == "js", Sample: true, ShellVersion: "web", SystemLanguage: lang,
	})
	a := nui.New(b, nui.Options{Start: "/board"})
	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title: "Paddock", Width: 1440, Height: 900, MinWidth: 900, MinHeight: 600,
			TitleBarStyle: mygo.TitleBarHiddenInset, TitleBarHeight: nui.BarH,
			Transparent: true, Vibrancy: mygo.VibrancyUnderWindow,
			Content: ui.View(a.View),
		})
		a.Attach(win.Update)
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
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
