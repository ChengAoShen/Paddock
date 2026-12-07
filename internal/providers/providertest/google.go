// Package providertest has fake vendor endpoints for tests: nothing in a
// default test run reaches the network.
package providertest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// Google is a fake of Google's OAuth token endpoint and Code Assist.
type Google struct {
	*httptest.Server
	mu       sync.Mutex
	Bodies   map[string][]map[string]any // method -> request bodies
	Headers  map[string][]http.Header
	Refreshs int
	// Reply is the streamed answer; Tool makes it a function call.
	Reply string
	Tool  string
}

// NewGoogle starts the fake.
func NewGoogle(t *testing.T) *Google {
	g := &Google{Bodies: map[string][]map[string]any{}, Headers: map[string][]http.Header{}, Reply: "Bonjour"}
	g.Server = httptest.NewServer(http.HandlerFunc(g.serve))
	t.Cleanup(g.Close)
	return g
}

// Last is the last body of method.
func (g *Google) Last(method string) map[string]any {
	g.mu.Lock()
	defer g.mu.Unlock()
	bs := g.Bodies[method]
	if len(bs) == 0 {
		return nil
	}
	return bs[len(bs)-1]
}

func (g *Google) serve(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	if r.URL.Path == "/token" {
		g.mu.Lock()
		g.Refreshs++
		g.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"access_token":"fresh-token","expires_in":3600,"token_type":"Bearer"}`)
		return
	}
	if r.URL.Path == "/manifest" {
		fmt.Fprint(w, "version: 9.9.9\n")
		return
	}
	method := strings.TrimPrefix(r.URL.Path, "/v1internal:")
	var body map[string]any
	_ = json.Unmarshal(b, &body)
	g.mu.Lock()
	g.Bodies[method] = append(g.Bodies[method], body)
	g.Headers[method] = append(g.Headers[method], r.Header.Clone())
	g.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer fresh-token" {
		http.Error(w, `{"error":{"code":401,"message":"bad token","status":"UNAUTHENTICATED"}}`, 401)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	switch method {
	case "loadCodeAssist":
		fmt.Fprint(w, `{"cloudaicompanionProject":"proj-1","currentTier":{"id":"free-tier"},"paidTier":{"id":"g1-pro-tier"}}`)
	case "fetchAvailableModels":
		fmt.Fprint(w, `{"models":{"gemini-3-flash":{"quotaInfo":{"remainingFraction":0.75,"resetTime":"2100-01-01T00:00:00Z"}},"claude-sonnet-4-6":{},"chat_123":{},"gemini-old":{"disabled":true}}}`)
	case "retrieveUserQuotaSummary":
		fmt.Fprint(w, `{"groups":[{"displayName":"Gemini Models","buckets":[{"window":"5h","remainingFraction":0.6,"resetTime":"2100-01-01T00:00:00Z"},{"window":"weekly","remainingFraction":0.9,"resetTime":"2100-01-05T00:00:00Z"}]}]}`)
	case "retrieveUserQuota":
		fmt.Fprint(w, `{"buckets":[{"modelId":"gemini-2.5-pro","remainingFraction":0.5,"resetTime":"2100-01-01T00:00:00Z"},{"modelId":"x_vertex","remainingFraction":0}]}`)
	case "streamGenerateContent":
		w.Header().Set("Content-Type", "text/event-stream")
		g.mu.Lock()
		reply, tool := g.Reply, g.Tool
		g.mu.Unlock()
		if tool != "" {
			fmt.Fprintf(w, "data: {\"response\":{\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"functionCall\":{\"name\":%q,\"args\":{\"city\":\"Paris\"}},\"thoughtSignature\":\"sig\"}]},\"finishReason\":\"STOP\"}],\"usageMetadata\":{\"promptTokenCount\":12,\"candidatesTokenCount\":4,\"totalTokenCount\":16},\"responseId\":\"r1\"}}\n\n", tool)
			return
		}
		fmt.Fprint(w, `data: {"response":{"candidates":[{"content":{"role":"model","parts":[{"text":"`+reply+`"}]}}],"responseId":"r1"}}`+"\n\n")
		fmt.Fprint(w, `data: {"response":{"candidates":[{"content":{"role":"model","parts":[{"text":""}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":12,"candidatesTokenCount":4,"totalTokenCount":16}}}`+"\n\n")
	default:
		http.Error(w, "unknown method "+method, 404)
	}
}
