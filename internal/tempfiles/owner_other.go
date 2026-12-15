//go:build !unix && !windows

package tempfiles

import "os"

// ownedByMe: elsewhere (the website demo's WebAssembly) nothing is swept.
func ownedByMe(os.FileInfo) bool { return false }

// alive: with no processes to ask, every process counts as running.
func alive(int) bool { return true }
