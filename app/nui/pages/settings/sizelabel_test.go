package settings

import (
	"testing"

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
