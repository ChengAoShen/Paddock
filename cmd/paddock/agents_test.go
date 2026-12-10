package main

import (
	"testing"

	"paddock/internal/agentd"
)

func TestRedact(t *testing.T) {
	for in, want := range map[string]string{
		`  "apiKey": "sk-123",`:            `  "apiKey": ***`,
		`api_key = "sk-123"`:               `api_key = ***`,
		`  access_token: abc`:              `  access_token: ***`,
		`"Authorization": "Bearer x"`:      `"Authorization": ***`,
		`keys = ["a"]`:                     `keys = ***`,
		`  "maxTokens": 65536,`:            `  "maxTokens": 65536,`,
		`max_tokens = 8192`:                `max_tokens = 8192`,
		`  "contextTokens": 262144`:        `  "contextTokens": 262144`,
		`  "model": "fake/gemini-2.5-pro"`: `  "model": "fake/gemini-2.5-pro"`,
		`  "apiKey": "paddock",`:           `  "apiKey": "paddock",`,
		`no separator key here`:            `no separator key here`,
	} {
		if got := redact(in); got != want {
			t.Errorf("redact(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAgentsListCanonicalID(t *testing.T) {
	if got := agentd.CanonicalID("agy"); got != "antigravity" {
		t.Errorf("agy lists as %q", got)
	}
}
