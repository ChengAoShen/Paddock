package nui

import (
	"github.com/egoist/mygo/ui"
)

// More optional abilities of the shell, for the lists' pages
// (conversations, deliverables), the frame's memory and the phone's Me
// tab. As with the others in backend.go, a page checks for one with a
// type assertion on App.Backend() and hides what is missing: the browser
// build and the tests have none of them, but UIState.

// WebPane is a web page shown inside a native view (ui.WebView): a
// *mygo.WebView, which the page closes when it no longer shows it.
type WebPane interface {
	ui.NativeWebView
	Close() error
}

// WebViews makes web views in the desktop window: an HTML deliverable or
// a PDF, which the system's web engine draws. url comes from FileURLs;
// untrusted pages (an agent's HTML) call no Go method and reach nothing
// of the app. Only the desktop app implements it: package mygo's window
// is not part of nui's WebAssembly build.
type WebViews interface {
	NewWebView(url string, untrusted bool) (WebPane, error)
}

// FileSaver saves bytes to a file the person chooses (the save dialog on
// desktops, the system's picker on phones). It returns where they went,
// "" when canceled.
type FileSaver interface {
	SaveFile(name string, data []byte) (string, error)
}

// Revealer shows a file selected in the system's file manager (Finder,
// Explorer, the desktop's file manager): Show in Finder.
type Revealer interface {
	Reveal(path string)
}

// UIState keeps the frame's own state between launches: the collapsed
// rail, the tree rows opened and closed. The bytes are the App's (JSON);
// the shell keeps them in a small file beside its settings.
type UIState interface {
	LoadUIState() []byte
	SaveUIState(b []byte) error
}

// Pairing pairs this device with a Hub (the phone's Me tab, onboarding).
// A pairing that succeeds switches the data source to the Hub, which
// reaches the App as EventSource.
type Pairing interface {
	// ScanPairingCode opens the camera to scan a Hub's code (phones).
	ScanPairingCode() error
	// PairWith pairs with an offer pasted from `paddock pair`; it returns
	// the Hub's name.
	PairWith(offer string) (string, error)
}
