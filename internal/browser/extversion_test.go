package browser

import "testing"

func TestExtOutdated(t *testing.T) {
	b := New(t.TempDir())
	if err := b.SaveSettings(Settings{Mode: ModeExtension}); err != nil {
		t.Fatal(err)
	}
	const mine = "chrome-extension://abcdefghijklmnop"
	is := func(want bool, why string) {
		t.Helper()
		if b.ExtOutdated() != want {
			t.Errorf("%s: outdated %v", why, !want)
		}
	}
	is(false, "never heard from")
	b.noteExt("", "")
	is(true, "one from before it said its version")
	b.noteExt(ExtVersion(), mine)
	is(false, "the one carried")
	b.noteExt("0.0.1", "")
	is(true, "an older one")
	b.noteExt("0.0.1", storeOrigin)
	is(false, "the store's, which Chrome updates")
	b.noteExt("0.0.1", "")
	is(false, "the store's checking in")
	b.noteExt("0.0.1", mine)
	if err := b.SaveSettings(Settings{Mode: ModeDedicated}); err != nil {
		t.Fatal(err)
	}
	is(false, "not in use")
}
