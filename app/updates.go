package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"paddock/app/bundle"
	"paddock/internal/hotupdate"
)

// pagesPublicKey verifies page bundles. It is the development key
// (app/keys/dev-pages.pub); release builds replace it with
// -ldflags "-X main.pagesPublicKey=…" and the matching private key signs
// the release feed.
var pagesPublicKey = "AWICUOXdTJPQGRnRWJNWfXEFUgYye9X7HsxoiS834io="

// pagesFeed is where page bundles are published: <feed>/<channel>.json.
var pagesFeed = "https://dl.catvinci.com/paddock/pages"

// pages is the page updater, nil if it could not start.
var pages *hotupdate.Updater

var (
	reloadMu  sync.Mutex
	reloaders []func()
)

// onReload registers a function that reloads a page (a web view, a tab's
// window) after the bundle changed.
func onReload(fn func()) {
	reloadMu.Lock()
	reloaders = append(reloaders, fn)
	reloadMu.Unlock()
}

// reloadPages reloads every page of the app from the bundle now served.
func reloadPages() {
	reloadMu.Lock()
	fns := append([]func(){}, reloaders...)
	reloadMu.Unlock()
	for _, fn := range fns {
		fn()
	}
	broadcastPagesStatus()
}

func broadcastPagesStatus() {
	if pages != nil {
		PagesStatusChanged.Broadcast(pages.Status())
	}
}

// setupPages opens the page updater and switches to a bundle downloaded
// during the last run, before any page loads.
func setupPages(dataDir string) {
	feed := pagesFeed
	if v := os.Getenv("PADDOCK_PAGES_FEED"); v != "" {
		feed = v
	}
	pub, err := hotupdate.ParsePublicKey(pagesPublicKey)
	if err != nil {
		log.Printf("pages: %v", err)
		return
	}
	builtin, builtinVersion := bundle.Files()
	timeout := hotupdate.DefaultReadyTimeout
	if v, err := time.ParseDuration(os.Getenv("PADDOCK_PAGES_READY_TIMEOUT")); err == nil && v > 0 {
		timeout = v
	}
	pages, err = hotupdate.New(hotupdate.Options{
		Root:           filepath.Join(dataDir, "pages"),
		PublicKey:      pub,
		ShellVersion:   shellVersion(),
		Channel:        settings.get().PagesChannel,
		FeedURL:        feed,
		Builtin:        builtin,
		BuiltinVersion: builtinVersion,
		ReadyTimeout:   timeout,
		HTTP:           &http.Client{Timeout: 60 * time.Second},
		Logf:           log.Printf,
	})
	if err != nil {
		log.Printf("pages: %v", err)
		pages = nil
		return
	}
	if _, err := pages.Activate(onPagesRolledBack); err != nil {
		log.Printf("pages: %v", err)
	}
	log.Printf("pages: serving %s (builtin %s, feed %s)", pages.Serving(), builtinVersion, feed)
}

// onPagesRolledBack reloads the pages from the version rolled back to.
func onPagesRolledBack(failed string) {
	log.Printf("pages: %s rolled back; reloading %s", failed, pages.Serving())
	reloadPages()
	if desktop != nil {
		desktop.toast("Pages " + failed + " did not start; went back to " + pages.Serving())
	}
}

// checkPages downloads a newer bundle, if the feed has one. It switches
// on the next load, or now with activatePages.
func checkPages(ctx context.Context) error {
	if pages == nil {
		return errors.New("no page updater")
	}
	m, err := pages.Check(ctx)
	if errors.Is(err, hotupdate.ErrNoUpdate) {
		broadcastPagesStatus()
		return nil
	}
	if err != nil {
		broadcastPagesStatus()
		return err
	}
	log.Printf("pages: downloading %s", m.Version)
	if err := pages.Download(ctx, m); err != nil {
		broadcastPagesStatus()
		return err
	}
	broadcastPagesStatus()
	if desktop != nil {
		desktop.pagesReady(m.Version)
	}
	return nil
}

// activatePages switches to the pending bundle and reloads.
func activatePages() error {
	if pages == nil {
		return errors.New("no page updater")
	}
	switched, err := pages.Activate(onPagesRolledBack)
	if err != nil {
		return err
	}
	if !switched {
		return errors.New("no page update is waiting")
	}
	reloadPages()
	return nil
}

// watchPages checks at startup and then periodically.
func watchPages() {
	interval := 30 * time.Minute
	if v, err := time.ParseDuration(os.Getenv("PADDOCK_PAGES_CHECK")); err == nil && v > 0 {
		interval = v
	}
	go func() {
		time.Sleep(3 * time.Second)
		for {
			if settings.get().AutoUpdatePages {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
				if err := checkPages(ctx); err != nil && !strings.Contains(err.Error(), "no such host") {
					log.Printf("pages: %v", err)
				}
				cancel()
			}
			time.Sleep(interval)
		}
	}()
}

// shellVersion is the shell's version from mygo.json, or the fallback for
// a plain go build.
func shellVersion() string {
	if v := mygo.App.Version(); v != "" && v != "0.0.0" {
		return v
	}
	return "1.0.0"
}
