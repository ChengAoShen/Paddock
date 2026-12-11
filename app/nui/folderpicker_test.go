package nui

import "testing"

// A FolderPicker not opened is closed; Close forgets what it would use.
func TestFolderPickerClosed(t *testing.T) {
	var nilFP *FolderPicker
	if nilFP.IsOpen() {
		t.Fatal("a nil picker is open")
	}
	fp := &FolderPicker{open: true, use: func(string) {}}
	if !fp.IsOpen() {
		t.Fatal("not open")
	}
	fp.Close()
	if fp.IsOpen() || fp.use != nil {
		t.Fatalf("still open: %+v", fp)
	}
}
