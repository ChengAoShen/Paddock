package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRunWithNothingGivenStartsNothing(t *testing.T) {
	for _, args := range [][]string{nil, {}, {"--yes"}, {"--dir", "/tmp"}, {"  "}} {
		var out bytes.Buffer
		_, err := parseRun(args, &out)
		if err != errRunUsage {
			t.Errorf("%q: err = %v, want the usage error", args, err)
		}
		if !strings.Contains(out.String(), "usage: paddock run") {
			t.Errorf("%q: no usage printed: %s", args, out.String())
		}
	}
}

func TestRunWithAnAgentOrPromptStarts(t *testing.T) {
	for _, c := range []struct {
		args  []string
		agent string
		text  string
	}{
		{[]string{"fix", "the", "bug"}, "claude", "fix the bug"},
		{[]string{"--agent", "codex"}, "codex", ""},
		{[]string{"-agent=agy"}, "agy", ""},
		{[]string{"--list"}, "claude", ""},
	} {
		o, err := parseRun(c.args, &bytes.Buffer{})
		if err != nil || o.req.Agent != c.agent || o.text != c.text {
			t.Errorf("%q: %+v %v", c.args, o, err)
		}
	}
	if _, err := parseRun([]string{"--image", "a.png"}, &bytes.Buffer{}); err != nil {
		t.Errorf("an image alone is a prompt: %v", err)
	}
}

func TestRunUnattendedFlags(t *testing.T) {
	for _, args := range [][]string{{"--mode", "bypass", "--yes", "go"}, {"-mode=bypass", "-yes", "go"}} {
		o, err := parseRun(args, &bytes.Buffer{})
		if err != nil {
			t.Fatal(err)
		}
		if o.req.Mode != "bypass" || !o.req.AutoApprove || o.text != "go" {
			t.Errorf("%q: %+v", args, o.req)
		}
	}
	o, _ := parseRun([]string{"--mode", "auto", "go"}, &bytes.Buffer{})
	if o.req.Mode != "auto" || o.req.AutoApprove {
		t.Errorf("auto: %+v", o.req)
	}
}

func TestRunUsageNamesUnattendedFlags(t *testing.T) {
	var out bytes.Buffer
	_, _ = parseRun([]string{"-h"}, &out)
	for _, w := range []string{"--mode", "bypass", "--yes", "unattended"} {
		if !strings.Contains(out.String(), w) {
			t.Errorf("help lacks %q:\n%s", w, out.String())
		}
	}
}
