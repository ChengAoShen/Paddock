package main

import "testing"

// --help, -h and help print usage and start nothing, for every command.
func TestWantsHelp(t *testing.T) {
	for _, c := range []struct {
		args  []string
		topic string
		ok    bool
	}{
		{[]string{"gateway", "--help"}, "gateway", true},
		{[]string{"gateway", "-h"}, "gateway", true},
		{[]string{"help", "devices"}, "devices", true},
		{[]string{"help"}, "", true},
		{[]string{"--help"}, "", true},
		{[]string{"-h"}, "", true},
		{[]string{"team", "start", "--help"}, "team", true},
		{[]string{"models", "-h"}, "models", true},
		{[]string{"gateway"}, "", false},
		{[]string{}, "", false},
		{[]string{"send", "to", "x", "-h"}, "", false}, // a word of the message, not a request for help
	} {
		topic, ok := wantsHelp(c.args)
		if topic != c.topic || ok != c.ok {
			t.Errorf("%q: %q %v, want %q %v", c.args, topic, ok, c.topic, c.ok)
		}
	}
	// Every registered command has a usage to print.
	for n, c := range commands {
		if c.usage == "" {
			t.Errorf("command %s has no usage", n)
		}
	}
}
