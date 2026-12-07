//go:build js

package main

import (
	"net/url"
	"syscall/js"
)

// queryLang reads ?lang= of the page.
func queryLang() string {
	q, err := url.ParseQuery(js.Global().Get("location").Get("search").String()[min(1, len(js.Global().Get("location").Get("search").String())):])
	if err != nil {
		return ""
	}
	return q.Get("lang")
}
