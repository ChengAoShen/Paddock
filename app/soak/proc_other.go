//go:build !darwin

package soak

import "errors"

// Usage is a process's memory and disk counters; read on macOS only.
type Usage struct {
	PID                        int
	Footprint, Resident        uint64
	DiskWritten, LogicalWrites uint64
	Name                       string
}

// ReadUsage is not available here: the soak test measures the macOS app.
func ReadUsage(pid int) (Usage, error) {
	return Usage{}, errors.New("soak: process counters are read on macOS only")
}

// Family is just the app's process here.
func Family(app int) []int { return []int{app} }
