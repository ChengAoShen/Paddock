//go:build js

package main

import (
	"net/url"
	"strings"
	"syscall/js"
)

// query reads the page's query (?lang=zh&phone).
func query() url.Values {
	s := js.Global().Get("location").Get("search").String()
	q, _ := url.ParseQuery(strings.TrimPrefix(s, "?"))
	return q
}

// queryLang reads ?lang= of the page.
func queryLang() string { return query().Get("lang") }

// queryTheme reads ?theme= of the page.
func queryTheme() string { return query().Get("theme") }

// queryPhone tells whether the page asks for the phone's layout (&phone).
func queryPhone() bool { return query().Has("phone") }

// hashRoute is the route in the URL's fragment ("#/session/a-lead"), ""
// without one.
func hashRoute() string {
	h := strings.TrimPrefix(js.Global().Get("location").Get("hash").String(), "#")
	if !strings.HasPrefix(h, "/") {
		return ""
	}
	return h
}

// onHashChange calls fn with the new route whenever the fragment changes:
// the website sets it from outside the frame (its "Try" shortcuts and the
// phone's tabs). MyGo's routers follow the tab's history only in a top
// window, not in a frame of another page.
func onHashChange(fn func(string)) {
	js.Global().Call("addEventListener", "hashchange", js.FuncOf(func(js.Value, []js.Value) any {
		if r := hashRoute(); r != "" {
			fn(r)
		}
		return nil
	}))
}

// drawn marks the page once the app has drawn (data-drawn on the root
// element, and a "drawn" event), so that the website shows the frame then.
func drawn() {
	js.Global().Call("setTimeout", js.FuncOf(func(js.Value, []js.Value) any {
		js.Global().Get("document").Get("documentElement").Get("dataset").Set("drawn", "1")
		js.Global().Call("dispatchEvent", js.Global().Get("Event").New("drawn"))
		return nil
	}), 50)
}
