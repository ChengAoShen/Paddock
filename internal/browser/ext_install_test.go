package browser

import (
	"archive/zip"
	"reflect"
	"testing"
)

func TestExtensionsPageCommand(t *testing.T) {
	mac := Install{Name: "Google Chrome", Path: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"}
	name, args := openPageCommand("darwin", mac, "chrome://extensions")
	if name != "open" || !reflect.DeepEqual(args, []string{"-a", "/Applications/Google Chrome.app", "chrome://extensions"}) {
		t.Fatalf("darwin: %s %v", name, args)
	}
	lin := Install{Name: "chrome", Path: "/usr/bin/google-chrome"}
	name, args = openPageCommand("linux", lin, "chrome://extensions")
	if name != lin.Path || !reflect.DeepEqual(args, []string{"chrome://extensions"}) {
		t.Fatalf("linux: %s %v", name, args)
	}
}

func TestEnsureExtensionWritesZip(t *testing.T) {
	b := New(t.TempDir())
	if _, err := b.EnsureExtension(); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(b.ExtensionZip())
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	have := map[string]bool{}
	for _, f := range zr.File {
		have[f.Name] = true
	}
	for _, want := range []string{"manifest.json", "background.js", "config.json", "icons/icon16.png"} {
		if !have[want] {
			t.Errorf("zip lacks %s (has %v)", want, have)
		}
	}
}
