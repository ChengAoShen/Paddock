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

// The bounds of what is typed are the whole message's: a conversation with
// images is told in many texts, and only its start and end are typed.
func TestSplitTextsAcrossImages(t *testing.T) {
	var texts []string
	for range 37 {
		texts = append(texts, strings.Repeat("a line of a tool's output\n", 60<<10/26))
	}
	typed, pasted := 0, 0
	for i, sp := range splitTexts(texts) {
		if got := strings.Join(sp.head, "") + sp.middle + strings.Join(sp.tail, ""); got != texts[i] {
			t.Fatalf("text %d changed", i)
		}
		typed += len(strings.Join(sp.head, "")) + len(strings.Join(sp.tail, ""))
		pasted += len(sp.middle)
	}
	if typed > typedHead+typedTail || pasted == 0 {
		t.Fatalf("typed %d, pasted %d", typed, pasted)
	}
	if sp := splitTexts([]string{"hello"})[0]; sp.middle != "" || strings.Join(sp.head, "")+strings.Join(sp.tail, "") != "hello" {
		t.Fatalf("a short message: %+v", sp)
	}
}
