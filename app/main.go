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
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/protocol"

	"paddock/app/client"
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
// On phones, files go through the per-launch loopback decrypting proxy.
func fileURL(ref string) string {
	if strings.HasPrefix(ref, "data:") || strings.HasPrefix(ref, "/") {
		return ref
	}
	rel := "/_files/" + url.PathEscape(ref)
	if isPhone() {
		return phoneFiles.URL(rel)
	}
	return rel
}

// mediaURL is the URL of the page that plays a deliverable (kind "video"
// or "audio") on the app's origin.
func mediaURL(ref, kind string) string {
	rel := "/_play/" + url.PathEscape(ref) + "?kind=" + url.QueryEscape(kind)
	if isPhone() {
		return phoneFiles.URL(rel)
	}
	return rel
}

// playerPage is a page with the web engine's player for src.
func playerPage(src, kind string) string {
	tag := `<video controls playsinline preload="metadata" src="` + html.EscapeString(src) + `"></video>`
	if kind == "audio" {
		tag = `<audio controls preload="metadata" src="` + html.EscapeString(src) + `"></audio>`
	}
	return `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width">
<style>html,body{margin:0;height:100%;background:light-dark(#f4f4f5,#18181b);color-scheme:light dark}
body{display:flex;align-items:center;justify-content:center}video{max-width:100%;max-height:100%}audio{width:min(560px,90%)}</style>
</head><body>` + tag + `</body></html>`
}

// filesHandler serves the app's origin: the data source's files under
// /_files/, nothing else.
func filesHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ref, ok := strings.CutPrefix(r.URL.Path, "/_play/"); ok {
			ref, _ = url.PathUnescape(ref)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			_, _ = io.WriteString(w, playerPage(fileURL(ref), r.URL.Query().Get("kind")))
			return
		}
		if ref, ok := strings.CutPrefix(r.URL.Path, "/_files/"); ok {
			ref, _ = url.PathUnescape(ref)
			// A deliverable streams from the Hub, in the ranges a player
			// asks for, never read whole.
			if fs, ok := data.source().(client.HubLink); ok && strings.HasPrefix(ref, "dlv:") {
				res, err := fs.StreamFile(r.Context(), ref, r.Header.Get("Range"))
				if err == nil {
					defer res.Body.Close()
					for _, h := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "Last-Modified"} {
						if v := res.Header.Get(h); v != "" {
							w.Header().Set(h, v)
						}
					}
					w.Header().Set("Cache-Control", "no-cache")
					w.WriteHeader(res.StatusCode)
					_, _ = io.Copy(w, res.Body)
					return
				}
				if !errors.Is(err, client.ErrUnsupported) {
					http.Error(w, err.Error(), http.StatusNotFound)
					return
				}
			}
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
	startMemLimit() // a soft heap limit that follows the live heap (memlimit.go)
	dumpHeaps()
	profileCPU()
	useDesktopPlugins()

	// The app's origin (mygo://localhost, http://mygo.localhost on
	// Windows, https://mygo.localhost on Android) serves the files the
	// web views show.
	if err := protocol.Handle("mygo", filesHandler()); err != nil {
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
		// The workspaces kept of paired Hubs (wscache.go): the app's cache
		// folder (on iOS, Library/Caches: in no backup); a data directory
		// of its own keeps them there instead.
		if os.Getenv("PADDOCK_HOME") != "" {
			wsCacheDir = filepath.Join(dir, "cache")
		} else if c, err := mygo.App.Path(mygo.PathCache); err == nil {
			wsCacheDir = c
		}
		link.dir = dir // before settings: whether a Hub is paired decides the sample
		go startupHousekeeping()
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
