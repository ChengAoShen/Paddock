// Paddock is the client app: one codebase for macOS, Windows, Linux, iOS
// and Android, all MyGo native UI: the pages are package nui (a glass
// frame on desktops, the system's tab bar on phones), and the shell adds
// the menus, native terminals, QR pairing, notifications and push. A web
// view shows only what is itself a web page (an HTML deliverable, a dev
// preview), from the app's origin (/_files/). The app updates as a whole
// (MyGo's updater; phones through their stores).
//
//	go tool mygo dev
package main

import (
	"fmt"

	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/egoist/mygo"

	"paddock/internal/browser"
	"paddock/internal/config"
	"paddock/internal/mcpbus"
	"paddock/internal/native"
	"paddock/internal/shellenv"
	"paddock/internal/signin"
)

var (
	data  = &Paddock{}
	shell = &Shell{}
)

func isPhone() bool { return phoneOS }

// phoneOS: this build runs on a phone (a variable for tests).
var phoneOS = runtime.GOOS == "ios" || runtime.GOOS == "android"

// fileURL is the URL of a deliverable ("dlv:<id>") or an attachment
// ("att:<hash>") on the app's origin, for the web views that show them.
func fileURL(ref string) string {
	if strings.HasPrefix(ref, "data:") || strings.HasPrefix(ref, "/") {
		return ref
	}
	return "/_files/" + url.PathEscape(ref)
}

// filesHandler serves the app's origin: the data source's files under
// /_files/, nothing else.
func filesHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ref, ok := strings.CutPrefix(r.URL.Path, "/_files/"); ok {
			ref, _ = url.PathUnescape(ref)
			mime, b, err := data.source().File(r.Context(), ref)
			if err != nil {
				http.Error(w, err.Error(), http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", mime)
			w.Header().Set("Cache-Control", "no-cache")
			_, _ = w.Write(b)
			return
		}
		http.NotFound(w, r)
	})
}

func main() {
	// Claude Code, signing in for Paddock, handed over the page to open
	if signin.TookOpenedURL(os.Args[1:]) {
		return
	}
	// agentd, running inside the app, starts each agent's `paddock` MCP
	// server as this executable with "mcp-bus" (internal/team): serve it
	// and exit, before any window
	// …and an agent through Paddock's driver of its own protocol
	if len(os.Args) > 2 && os.Args[1] == "acp-native" {
		if err := native.Main(os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, "paddock acp-native:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "mcp-bus" {
		if err := mcpbus.Main(); err != nil {
			fmt.Fprintln(os.Stderr, "paddock mcp-bus:", err)
			os.Exit(1)
		}
		return
	}
	// …and the `browser` MCP server (Playwright MCP on Paddock's browser)
	if len(os.Args) > 1 && os.Args[1] == "mcp-browser" {
		home := os.Getenv(browser.EnvHome)
		if home == "" {
			home = config.Home()
		}
		if err := browser.MCPMain(home); err != nil {
			fmt.Fprintln(os.Stderr, "paddock mcp-browser:", err)
			os.Exit(1)
		}
		return
	}
	log.SetFlags(log.Ltime)
	// Opened from Finder or a launcher, the app gets a bare PATH and
	// would not see agents installed in ~/.local/bin, Homebrew, npm etc.
	if !phoneOS {
		shellenv.Fix()
	}
	// A soft limit on the Go heap (docs/archive/CONCEPTS-愿景-2026-11.md §13.5: the client stays
	// under 300 MB): the GC works harder near it rather
	// than letting garbage double the heap. GOMEMLIMIT overrides it.
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(64 << 20)
	}
	dumpHeaps()
	useDesktopPlugins()

	// The app's origin (mygo://localhost, http://mygo.localhost on
	// Windows, https://mygo.localhost on Android) serves the files the
	// web views show.
	if err := mygo.Protocol.Handle("mygo", filesHandler()); err != nil {
		log.Fatal(err)
	}

	if phoneOS {
		// Before Run, to get the link the app was launched with.
		mygo.App.OnOpenURL(openPairLink)
	}
	mygo.App.WhenReady(func() {
		dir, err := mygo.App.Path(mygo.PathUserData)
		if v := os.Getenv("PADDOCK_HOME"); v != "" {
			// A data directory of its own: a second instance (the soak
			// test) that must not share settings with the user's.
			dir, err = v, os.MkdirAll(v, 0o755)
		}
		if err != nil || dir == "" {
			dir = filepath.Join(os.TempDir(), "paddock")
		}
		startLog(dir)
		link.dir = dir // before settings: whether a Hub is paired decides the sample
		settings.load(dir)
		applyTheme(settings.get().Theme)
		data.use(settings.get().Source)
		if isPhone() {
			startPhone()
		} else {
			startDesktop()
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
