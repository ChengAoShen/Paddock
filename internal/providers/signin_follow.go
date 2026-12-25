package providers

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// A program signed in to another account, or signed in again, is followed
// within seconds (the gateway asks FollowSignIn every signInEvery, and
// when a request finds no account), not at the next usage read, minutes
// later. The look is a stat of the files that hold the sign-ins; only when
// one was written are they read.

// signInStamps are the files' stamps at the last look. Its owner's lock
// guards it.
type signInStamps map[string]string

// moved notes files' stamps and says whether one changed since the last look.
func (s signInStamps) moved(files ...string) bool {
	any := false
	for _, f := range files {
		now := ""
		if fi, err := os.Stat(f); err == nil {
			now = fmt.Sprint(fi.ModTime().UnixNano(), fi.Size())
		}
		if was, seen := s[f]; !seen || was != now {
			s[f], any = now, true
		}
	}
	return any
}

// keychainFile is the file macOS keeps the login keychain in, where Claude
// Code and Antigravity keep their sign-ins; "" elsewhere. It is written for
// other programs' items too: a stamp only says to look.
func keychainFile() string {
	if runtime.GOOS != "darwin" {
		return ""
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, "Library", "Keychains", "login.keychain-db")
}

// authFiles are homes' auth.json (Codex, Grok Build).
func authFiles(homes []string) []string {
	var out []string
	for _, h := range homes {
		out = append(out, filepath.Join(h, "auth.json"))
	}
	return out
}
