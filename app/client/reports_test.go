package client

import (
	"testing"
)

func TestReportShownLines(t *testing.T) {
	r := Report{Summary: "one\n\n two\nthree\nfour"}
	if got := r.ShownLines(); len(got) != 3 || got[1] != "two" {
		t.Fatalf("%q", got)
	}
	r.Lines = []string{"x"}
	if got := r.ShownLines(); len(got) != 1 {
		t.Fatalf("%q", got)
	}
}
