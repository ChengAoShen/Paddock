// Paddock is the client app: one codebase for macOS, Windows, Linux, iOS
// and Android. The shell is MyGo native UI (a Liquid Glass sidebar and
// toolbar on desktops, the system's tab bar on phones, a native terminal,
// QR pairing, push); the pages are a hot-updatable web frontend
// (frontend/, Preact) served from signed bundles (internal/hotupdate)
// and calling Go through MyGo's typed IPC (Paddock, Shell).
//
//	npm --prefix frontend run build && go tool mygo dev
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

	"paddock/internal/mcpbus"
	"paddock/internal/native"
)

var (
	data  = &Paddock{}
	shell = &Shell{}
)

func isPhone() bool { return runtime.GOOS == "ios" || runtime.GOOS == "android" }

// fileURL is the page-relative URL of a deliverable ("dlv:<id>") or an
// attachment ("att:<hash>"), served on the pages' own origin.
func fileURL(ref string) string {
	if strings.HasPrefix(ref, "data:") || strings.HasPrefix(ref, "/") {
		return ref
	}
	return "/_files/" + url.PathEscape(ref)
}

// pagesHandler serves the app's origin: files of the data source under
// /_files/, the active page bundle everywhere else.
func pagesHandler() http.Handler {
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
		if pages == nil {
			http.Error(w, "pages unavailable", http.StatusServiceUnavailable)
			return
		}
		pages.Handler().ServeHTTP(w, r)
	})
}

func main() {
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
	log.SetFlags(log.Ltime)
	// A soft limit on the Go heap (CONCEPTS.md §13.5: the client stays
	// under 300 MB with its web view): the GC works harder near it rather
	// than letting garbage double the heap. GOMEMLIMIT overrides it.
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(64 << 20)
	}
	dumpHeaps()
	mygo.Bind(data)
	mygo.Bind(shell)
	useDesktopPlugins()

	// The app's origin (mygo://localhost, http://mygo.localhost on
	// Windows, https://mygo.localhost on Android) serves the hot-updated
	// bundle instead of a frontend embedded by the CLI.
	if err := mygo.Protocol.Handle("mygo", pagesHandler()); err != nil {
		log.Fatal(err)
	}

	mygo.App.WhenReady(func() {
		dir, err := mygo.App.Path(mygo.PathUserData)
		if v := os.Getenv("PADDOCK_HOME"); v != "" {
			// A data directory of its own: a second instance (the soak
			// test) that must not share settings and pages with the user's.
			dir, err = v, os.MkdirAll(v, 0o755)
		}
		if err != nil || dir == "" {
			dir = filepath.Join(os.TempDir(), "paddock")
		}
		settings.load(dir)
		link.dir = dir
		applyTheme(settings.get().Theme)
		setupPages(dir)
		data.use(settings.get().Source)
		if isPhone() {
			startPhone()
		} else {
			startDesktop()
		}
		watchPages()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
