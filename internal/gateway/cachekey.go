package gateway

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"paddock/internal/providers"
)

// cacheKeyField routes a conversation on OpenAI's and Mistral's chat
// completions to the server that holds its prompt cache.
const cacheKeyField = "prompt_cache_key"

// addsCacheKey says a Chat request to t goes with a prompt cache key for
// its conversation when the client sent none: OpenAI's API with a key,
// Mistral's, and a provider the user added by its address, which may be a
// relay in front of OpenAI's (one refuses a request without it). Other
// vendors' presets and signed-in accounts get nothing they didn't before,
// nor does one that turned the key away (keyRefused). (magpie's
// ownCacheKey, gateway.go)
func (g *Gateway) addsCacheKey(t Target) bool {
	kp, ok := t.Provider.(*providers.KeyProvider)
	if !ok {
		return false
	}
	if _, refused := g.keyRefused.Load(t.Provider.ID()); refused {
		return false
	}
	switch kp.Billing().Preset {
	case "", "openai", "mistral":
		return true
	}
	return false
}

// chatCacheKey is the prompt_cache_key a Chat request to t goes with: the
// client's own, else, where t takes one (addsCacheKey), the conversation's
// session, else its first user message, hashed into a UUID's shape, the
// same every turn and naming nothing of the client (magpie's cacheKeyOf).
func (g *Gateway) chatCacheKey(in *inbound, t Target) string {
	if in.cacheKey != "" {
		return in.cacheKey
	}
	if !g.addsCacheKey(t) {
		return ""
	}
	h := sha256.New()
	if s := in.logSession(); s != "" {
		h.Write([]byte("session\x00" + s))
	} else {
		h.Write([]byte("first\x00"))
		for _, m := range in.hub.Messages {
			if m.Role != "user" {
				continue
			}
			b, _ := json.Marshal(m.Content)
			h.Write(b)
			break
		}
	}
	x := hex.EncodeToString(h.Sum(nil)[:16])
	return x[:8] + "-" + x[8:12] + "-" + x[12:16] + "-" + x[16:20] + "-" + x[20:]
}

// withoutField is a JSON body without its top-level field, and whether it
// had it.
func withoutField(body []byte, field string) ([]byte, bool) {
	if !bytes.Contains(body, []byte(`"`+field+`"`)) {
		return body, false
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(body, &m) != nil {
		return body, false
	}
	if _, ok := m[field]; !ok {
		return body, false
	}
	delete(m, field)
	b, err := json.Marshal(m)
	if err != nil {
		return body, false
	}
	return b, true
}
