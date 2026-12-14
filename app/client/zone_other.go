//go:build !windows

package client

// windowsZone: only Windows names its zone in the registry.
func windowsZone() string { return "" }
