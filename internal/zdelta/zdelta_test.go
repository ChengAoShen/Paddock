package zdelta

import (
	"bytes"
	"strings"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	base := []byte(strings.Repeat(`{"id":"s1","status":"idle","title":"A task"},`, 200))
	body := bytes.Replace(base, []byte(`"idle"`), []byte(`"running"`), 1)
	for _, b := range [][]byte{nil, base[:10], base} {
		z := Encode(body, b)
		out, err := Decode(z, b, 1<<20)
		if err != nil || !bytes.Equal(out, body) {
			t.Fatalf("base %d: round trip failed: %v", len(b), err)
		}
	}
	if z := Encode(body, base); len(z) > 64 {
		t.Errorf("a one-field change costs %d bytes as a delta", len(z))
	}
	if _, err := Decode(Encode(body, base), base, 100); err == nil {
		t.Error("the limit was not kept")
	}
	// a wrong base is an error or a different body, never a panic
	if out, err := Decode(Encode(body, base), body, 1<<20); err == nil && bytes.Equal(out, body) {
		t.Log("decoded with another base")
	}
}

func BenchmarkDelta(b *testing.B) {
	base := []byte(strings.Repeat(`{"id":"s1","status":"idle","title":"A task"},`, 200))
	body := bytes.Replace(base, []byte(`"idle"`), []byte(`"running"`), 1)
	b.ReportAllocs()
	for b.Loop() {
		Decode(Encode(body, base), base, 1<<20)
	}
}
