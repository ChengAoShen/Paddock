//go:build ios || android

package main

import "paddock/app/client"

// A phone does not notify itself: the Hub it is paired with pushes to it
// (notify.go, on the desktop hosting that Hub).
func notifyWorkspace(prev, next *client.Workspace) {}
