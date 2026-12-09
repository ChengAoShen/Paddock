//go:build !unix

package config

// Elsewhere (Windows) the home does not move: nothing to lock or check.

func lockDir(string) func() { return func() {} }

func liveUse(string) string { return "" }
