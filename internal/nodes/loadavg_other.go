//go:build !darwin

package nodes

func sysLoadAvg() (float64, bool) { return 0, false }
