package gateway

import (
	"encoding/json"
	"net/http"
)

// countTokens estimates: about four characters a token is close enough
// for context meters.
func (g *Gateway) countTokens(w http.ResponseWriter, r *http.Request) {
	raw, _ := readBody(r)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]int{"input_tokens": len(raw) / 4})
}
