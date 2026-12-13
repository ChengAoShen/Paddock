package nui

import "testing"

// The sidebar's Browser entry opens the browser's page inside Extensions,
// not the old /browser.
func TestNavBrowserEntryInsideExtensions(t *testing.T) {
	if got := navPageOf("browser").path; got != "/library/browser" {
		t.Fatalf("the Browser entry goes to %q, want /library/browser", got)
	}
}
