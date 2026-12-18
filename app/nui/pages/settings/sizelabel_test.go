package settings

import (
	"strings"
	"testing"

	"paddock/app/client"
	"paddock/app/nui"
)

// A limit that is none of the menu's shows as it is, and No limit is
// always offered.
func TestSizeLabel(t *testing.T) {
	nui.SetLang("en")
	for mb, want := range map[int]string{0: "No limit", 20 << 10: "20 GB", 512: "512 MB", 1536: "1.5 GB"} {
		if got := sizeLabel(mb); got != want {
			t.Errorf("%d MB: %q, want %q", mb, got, want)
		}
	}
}

// What "Clean up now" freed, in one line.
func TestCleanupSummary(t *testing.T) {
	nui.SetLang("en")
	var r client.CleanupResult
	r.Caches.Conversations, r.Caches.Bytes, r.TempFiles, r.TempBytes = 3, 300<<20, 2, 1<<20
	got := cleanupSummary(r)
	for _, want := range []string{"Cleaned up:", "freed", "3 old conversations", "2 temporary files"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q has no %q", got, want)
		}
	}
	if got := cleanupSummary(client.CleanupResult{}); got != "Nothing to clean up: everything is within the limits." {
		t.Errorf("nothing freed: %q", got)
	}
}
