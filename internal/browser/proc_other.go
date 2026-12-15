//go:build !unix

package browser

// processRuns: not asked where there is no SingletonLock (Windows uses
// its lockfile); taken as running.
func processRuns(int) bool { return true }
