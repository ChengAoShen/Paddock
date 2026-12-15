package claudetui

import (
	"strings"
	"testing"
)

func TestParts(t *testing.T) {
	text := strings.Repeat("word ", 400) + "\n\n\nline\nline\nsee a.png now"
	ps := parts(text)
	if strings.Join(ps, "") != text {
		t.Fatal("parts lose text")
	}
	for _, p := range ps {
		if len(p) > partBytes || strings.Count(p, "\n") > partBreaks {
			t.Fatalf("part too big: %q", p)
		}
	}
	if pasteable("/help") != "\n/help" || pasteable("a\x1b[201~b\r\nc") != "a[201~b\nc" {
		t.Fatalf("%q %q", pasteable("/help"), pasteable("a\x1b[201~b\r\nc"))
	}
}
