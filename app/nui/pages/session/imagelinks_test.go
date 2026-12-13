package session

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestLinkLocalImages(t *testing.T) {
	for in, want := range map[string]string{
		"a ![chart](out/chart.png) b":            "a [chart](out/chart.png) b",
		"![](out/c.png)":                         "[out/c.png](out/c.png)",
		"![r](https://x.io/r.png)":               "![r](https://x.io/r.png)",
		"![d](data:image/png;base64,AAAA)":       "![d](data:image/png;base64,AAAA)",
		"![t](a.png \"title\") and plain [l](b)": "[t](a.png) and plain [l](b)",
	} {
		if got := linkLocalImages(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// A message that names an image file shows its alt text as a link, and the
// picture follows it and opens in the viewer.
func TestMessageImageShownAfterMessage(t *testing.T) {
	a, _ := newApp(t, "/session/a-frontend", false)
	tt := ui.NewTester(a.View, 1440, 1500)
	tt.Frame()
	found := false
	for _, s := range tt.Texts() {
		if strings.Contains(s, "Sign-in screen") {
			found = true
		}
		if strings.Contains(s, "screenshots/signin.png)") {
			t.Errorf("raw image syntax shown: %q", s)
		}
	}
	if !found {
		t.Fatalf("the message is not shown: %q", tt.Texts())
	}
	if err := tt.Click("Sign-in with passkey (screenshot)"); err != nil {
		t.Fatalf("no picture: %v", err)
	}
	tt.Frame()
	if got := a.Router.Path(); got != "/session/a-frontend" || pageStateOf(a).states["a-frontend"].viewer.Ref != "dlv:d-shot" {
		t.Fatalf("inline click changed route or missed the viewer: %q, %q", got, pageStateOf(a).states["a-frontend"].viewer.Ref)
	}
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("Open in Deliverables"); err != nil {
		t.Fatalf("%v in %q", err, tt.Menu())
	}
	tt.Frame()
	if got := a.Router.Path(); got != "/deliverables/d-shot" {
		t.Errorf("opened %q", got)
	}
}
