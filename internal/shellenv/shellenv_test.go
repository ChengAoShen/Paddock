package shellenv

import "testing"

func TestParse(t *testing.T) {
	out := []byte("banner\n" + startMark + "/a:/b" + endMark + "\nmore")
	if got := parse(out); got != "/a:/b" {
		t.Fatalf("parse = %q", got)
	}
	if got := parse([]byte("no marks")); got != "" {
		t.Fatalf("parse without marks = %q", got)
	}
}

func TestMerge(t *testing.T) {
	got := Merge("/usr/bin:/bin", "/home/u/.local/bin:/usr/bin", []string{"/opt/homebrew/bin", "/bin"})
	want := "/home/u/.local/bin:/usr/bin:/bin:/opt/homebrew/bin"
	if got != want {
		t.Fatalf("Merge = %q, want %q", got, want)
	}
}
