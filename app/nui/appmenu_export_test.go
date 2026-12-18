package nui

// SetAppMenuOS makes the top bar draw the ☰ as on goos; it returns the
// undo.
func SetAppMenuOS(goos string) func() {
	old := appMenuOS
	appMenuOS = goos
	return func() { appMenuOS = old }
}
