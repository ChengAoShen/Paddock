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
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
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
	log.SetFlags(log.Ltime)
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
