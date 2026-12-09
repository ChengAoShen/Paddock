//go:build ios || android

package main

// A phone's app has no Quit to ask about and no login to open at.
func askBeforeQuit(*desktopShell) {}
func startsInBackground() bool    { return false }
