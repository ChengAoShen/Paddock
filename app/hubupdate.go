package main

import (
	"github.com/egoist/mygo"

	"paddock/internal/nodes"
)

// appRelease is this app's Paddock release (0.0.6), "dev" for a
// development build, which is never compared as older or newer.
func appRelease() string {
	if mygo.IsDev() {
		return "dev"
	}
	return nodes.ReleaseName(mygo.App.Version())
}
