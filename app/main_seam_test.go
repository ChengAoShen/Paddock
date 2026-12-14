package main

func init() {
	// No main loop in tests: mygo's PreferredLanguages would wait forever.
	preferredLanguages = func() []string { return nil }
}
