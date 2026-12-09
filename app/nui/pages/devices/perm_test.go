package devices

import (
	"testing"

	"paddock/app/nui"
)

// The permission a pairing gives is named as its chips name it, in
// Chinese too: "View only" is 仅查看, not the Board's "View" (视图).
func TestPermOptsNamed(t *testing.T) {
	nui.SetLang("zh")
	defer nui.SetLang("en")
	if got := tr(permName, "view"); got != "仅查看" {
		t.Fatalf("view is %q", got)
	}
}
