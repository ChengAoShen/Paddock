package deliverview

import "testing"

func TestIsText(t *testing.T) {
	mp4 := []byte{0, 0, 0, 0x20, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm', 0, 0, 2, 0}
	for _, c := range []struct {
		b    []byte
		want bool
	}{
		{[]byte("hello\n世界"), true},
		{nil, true},
		{[]byte("a\x00b"), false},
		{[]byte{0xff, 0xfe, 'a'}, false},
		{mp4, false},
	} {
		if got := isText(c.b); got != c.want {
			t.Errorf("isText(%q) = %v, want %v", c.b, got, c.want)
		}
	}
}
