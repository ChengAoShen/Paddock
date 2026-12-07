//go:build !js

package main

import "os"

// queryLang is PADDOCK_LANG on desktops.
func queryLang() string { return os.Getenv("PADDOCK_LANG") }
