//go:build ios || android || js

package main

// Phones and the browser have no menu bar or notification area.
func (d *desktopShell) startTray() {}
