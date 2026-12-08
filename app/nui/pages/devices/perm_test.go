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
	var got []string
	for _, o := range permOpts() {
		got = append(got, o.Value+"="+o.Label)
	}
	if len(got) != 3 || got[0] != "view=仅查看" {
		t.Fatalf("options %q", got)
	}
}
