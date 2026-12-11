package nui

// LocalFiles works with files already on this device (a deliverable
// streamed to a temporary file): a copy saved where the person chooses
// (the save dialog, the phone's picker), and the file opened with the
// system's app for it (a video in the system's player).
type LocalFiles interface {
	SaveFileCopy(path, name string) (string, error)
	OpenPath(path string) error
}

// MediaURLs gives the URL of a page that plays a deliverable or an
// attachment ("dlv:<id>") with the web engine's own controls: kind is
// "video" or "audio". The page streams the file in ranges; the web
// views of WebViews load it.
type MediaURLs interface {
	MediaURL(ref, kind string) string
}
