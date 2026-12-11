package gateway

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"

	"paddock/internal/providers"
	"paddock/internal/translate"
)

// Gemini's generateContent, so Gemini CLI can use the gateway:
//
//	POST /v1beta/models/{model}:generateContent
//	POST /v1beta/models/{model}:streamGenerateContent?alt=sse
//	POST /v1beta/models/{model}:countTokens
//
// The model may be any the gateway resolves (group/coding, glm/glm-5…),
// and a request under /as/<model>/ runs on that one whatever it names
// (withAs: Antigravity CLI, which names only its own); the API key the
// program sends is ignored, as every agent's is.
func (g *Gateway) gemini(w http.ResponseWriter, r *http.Request) {
	rest := r.PathValue("rest")
	i := strings.LastIndex(rest, ":")
	if i < 0 {
		writeError(w, providers.Gemini, http.StatusNotFound, "not_found_error", "no method in "+r.URL.Path)
		return
	}
	model, method := strings.TrimPrefix(rest[:i], "models/"), rest[i+1:]
	if as := asModel(r.Context()); as != "" {
		model = as
	}
	raw, err := readBody(r)
	if err != nil {
		writeError(w, providers.Gemini, http.StatusBadRequest, "invalid_request_error", err.Error())
		return
	}
	switch method {
	case "countTokens":
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]int{"totalTokens": len(raw) / 4})
		return
	case "generateContent", "streamGenerateContent":
	default:
		writeError(w, providers.Gemini, http.StatusNotFound, "not_found_error", "unsupported method "+method)
		return
	}
	var gr translate.GeminiRequest
	if err := json.Unmarshal(raw, &gr); err != nil {
		writeError(w, providers.Gemini, http.StatusBadRequest, "invalid_request_error", "cannot parse request: "+err.Error())
		return
	}
	stream := method == "streamGenerateContent"
	hub, err := translate.GeminiToMessages(model, stream, gr)
	if err != nil {
		writeError(w, providers.Gemini, http.StatusBadRequest, "invalid_request_error", err.Error())
		return
	}
	in := &inbound{format: providers.Gemini, raw: raw, hub: hub, model: model, stream: stream, harness: detectHarness(r, providers.Gemini)}
	if stream && r.URL.Query().Get("alt") != "sse" {
		in.stream, in.geminiArray = false, true
	}
	sessionFrom(r, in)
	g.dispatch(w, r, in)
}

// listGeminiModels lists the models in Gemini's shape.
func (g *Gateway) listGeminiModels(w http.ResponseWriter, r *http.Request) {
	type entry struct {
		Name    string   `json:"name"`
		Display string   `json:"displayName"`
		Methods []string `json:"supportedGenerationMethods"`
	}
	methods := []string{"generateContent", "streamGenerateContent", "countTokens"}
	var out []entry
	for _, p := range g.provs() {
		for _, m := range p.Models(r.Context()) {
			out = append(out, entry{"models/" + p.ID() + "/" + m, m, methods})
		}
	}
	for _, gr := range g.groupList() {
		out = append(out, entry{"models/group/" + gr.ID, "group/" + gr.ID, methods})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"models": out})
}

// geminiStatus is Google's status name for an HTTP status.
func geminiStatus(status int) string {
	switch status {
	case 400, 422:
		return "INVALID_ARGUMENT"
	case 401:
		return "UNAUTHENTICATED"
	case 403:
		return "PERMISSION_DENIED"
	case 404:
		return "NOT_FOUND"
	case 429:
		return "RESOURCE_EXHAUSTED"
	case 503, 529:
		return "UNAVAILABLE"
	}
	return "INTERNAL"
}
