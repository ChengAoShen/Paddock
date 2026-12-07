//go:build !js

package main

import "os"

// queryLang is PADDOCK_LANG on desktops.
func queryLang() string { return os.Getenv("PADDOCK_LANG") }

// queryTheme is PADDOCK_THEME on desktops.
func queryTheme() string { return os.Getenv("PADDOCK_THEME") }

// queryPhone is PADDOCK_PHONE=1 on desktops.
func queryPhone() bool { return os.Getenv("PADDOCK_PHONE") == "1" }

// hashRoute is PADDOCK_ROUTE on desktops.
func hashRoute() string { return os.Getenv("PADDOCK_ROUTE") }

func onHashChange(func(string)) {}

func drawn() {}
