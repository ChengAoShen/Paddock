package gateway

import (
	"paddock/internal/providers"
	"paddock/internal/translate"
)

// An upstream on Anthropic's wire counts input_tokens as the part of the
// prompt neither read from the cache nor written to it. A vendor serving
// its own model behind a Messages endpoint can copy OpenAI's
// prompt_tokens, which takes the cache in, into input_tokens beside the
// cache read: booked as Anthropic counts, the cache was charged twice,
// once as input (magpie's cache_in_input.go: 13M input beside 12.9M read
// where the vendor counted 13M of prompt with 12.7M of it cached).
//
// The reply alone can't tell the two apart; the request can. A reply whose
// input is at least its cache, the cache most of it (3/4), and whose input
// alone is about the prompt sent (the body's bytes / 4, within 6/5), took
// its cache in, and its input is what the cache leaves. A provider's model
// that ever answers with less input than cache counts as Anthropic does,
// and is taken as told from then on (cacheApart).

const cacheMostNum, cacheMostDen = 3, 4
const estimateSlackNum, estimateSlackDen = 6, 5

// cacheOnce is u, an Anthropic-wire reply from t to a request of
// bodyLen bytes, with its cache counted once.
func (g *Gateway) cacheOnce(t Target, f providers.Format, bodyLen int, u translate.Usage) translate.Usage {
	if f != providers.Anthropic || t.Provider.Kind() == "claude" || isClaude(t.Model) {
		return u
	}
	key := t.Provider.ID() + "\x00" + t.Model
	c := u.CacheReadInputTokens + u.CacheCreationInputTokens
	if c <= 0 {
		return u
	}
	if u.InputTokens < c {
		g.cacheApart.Store(key, true)
		return u
	}
	if _, apart := g.cacheApart.Load(key); apart {
		return u
	}
	est := bodyLen / 4
	if est <= 0 || c*cacheMostDen < u.InputTokens*cacheMostNum || est*estimateSlackDen > u.InputTokens*estimateSlackNum {
		return u
	}
	u.InputTokens -= c
	return u
}
