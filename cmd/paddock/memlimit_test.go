package main

import (
	"os"
	"runtime/debug"
	"strings"
	"testing"
)

func TestDaemonMemoryDefaults(t *testing.T) {
	const initialGC = 123
	const initialLimit = 2 << 30
	defer debug.SetGCPercent(debug.SetGCPercent(initialGC))
	defer debug.SetMemoryLimit(debug.SetMemoryLimit(initialLimit))

	for _, command := range []string{"hub", "agentd", "gateway", "serve", "hub start", "accounts models"} {
		t.Run(command, func(t *testing.T) {
			t.Setenv("GOGC", "")
			t.Setenv("GOMEMLIMIT", "")
			for _, test := range []struct {
				name                      string
				overrideGC, overrideLimit bool
			}{
				{name: "unset"},
				{name: "GOGC", overrideGC: true},
				{name: "GOMEMLIMIT", overrideLimit: true},
				{name: "both", overrideGC: true, overrideLimit: true},
			} {
				t.Run(test.name, func(t *testing.T) {
					set := func(key, value string, override bool) {
						t.Helper()
						if override {
							t.Setenv(key, value)
						} else if err := os.Unsetenv(key); err != nil {
							t.Fatal(err)
						}
					}
					set("GOGC", "123", test.overrideGC)
					set("GOMEMLIMIT", "2GiB", test.overrideLimit)
					if isService(resolve(strings.Fields(command)).args) {
						applyDaemonMemoryDefaults()
					}
					wantGC, wantLimit := initialGC, int64(initialLimit)
					if command != "accounts models" {
						if !test.overrideGC {
							wantGC = 50
						}
						if !test.overrideLimit {
							wantLimit = 1 << 30
						}
					}
					if got := debug.SetGCPercent(initialGC); got != wantGC {
						t.Errorf("GOGC = %d, want %d", got, wantGC)
					}
					if got := debug.SetMemoryLimit(initialLimit); got != wantLimit {
						t.Errorf("GOMEMLIMIT = %d, want %d", got, wantLimit)
					}
				})
			}
		})
	}
}
