//go:build !unix && !windows

package providers

// processAlive: with no processes to ask (the website demo's WebAssembly),
// every process counts as running, so nothing is tidied away.
func processAlive(int) bool { return true }
