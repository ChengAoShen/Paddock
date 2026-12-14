package gateway

import (
	"bytes"
	"encoding/json"

	"paddock/internal/providers"
	"paddock/internal/translate"
)

// addedMark is the cache mark a translated request bound for an
// Anthropic-wire upstream is marked with (translate/cachemarks.go):
// Anthropic's default five minutes, or an hour for a Responses client's
// turns (Codex's, often further apart) to a Claude model, unless it asked
// its prompt kept in memory only or the provider turned the hour away
// before. A 1h write costs 2x the input price where a 5m one costs 1.25x,
// and a read 0.1x: one turn after a pause of 5 to 60 minutes, read where
// it would have been written again, pays for the dearer writes of dozens
// (magpie's addedMark, anthropic.go). Every mark added has the same ttl,
// so none comes after a shorter one, which Anthropic refuses.
func (g *Gateway) addedMark(in *inbound, t Target) json.RawMessage {
	if in.format == providers.Responses && isClaude(t.Model) && in.cacheRetention != "in_memory" {
		if _, refused := g.hourRefused.Load(t.Provider.ID()); !refused {
			return translate.CacheMark1h
		}
	}
	return translate.CacheMark5m
}

// hourMarksRefusal is a 400 over a cache mark's ttl: a relay that knows no
// ttl, or a 1h mark after a 5m one (magpie's hourMarksRefusal).
func hourMarksRefusal(body []byte) bool {
	return bytes.Contains(body, []byte("ttl")) && bytes.Contains(body, []byte("cache_control"))
}
