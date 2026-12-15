package team

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"paddock/internal/mcpbus"
	"paddock/internal/websearch"
)

// The web_search and web_fetch tools (internal/websearch).

func (h *Hub) webSearch(ctx context.Context, q string, n int) (mcpbus.Result, error) {
	if strings.TrimSpace(q) == "" {
		return mcpbus.Errorf("give a query"), nil
	}
	if n <= 0 || n > 20 {
		n = 8
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	res, err := h.opts.Search.Search(ctx, q, n)
	if err != nil {
		return mcpbus.Errorf("web search (%s): %v", h.opts.Search.Name(), err), nil
	}
	if len(res) == 0 {
		return mcpbus.Text("No results."), nil
	}
	var b strings.Builder
	for i, r := range res {
		fmt.Fprintf(&b, "%d. %s\n   %s\n", i+1, r.Title, r.URL)
		if r.Snippet != "" {
			fmt.Fprintf(&b, "   %s\n", r.Snippet)
		}
	}
	return mcpbus.Text(b.String()), nil
}

func (h *Hub) webFetch(ctx context.Context, raw string, max int) (mcpbus.Result, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return mcpbus.Errorf("give an http(s) URL"), nil
	}
	if max <= 0 {
		max = 20000
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	text, err := websearch.Fetch(ctx, h.opts.HTTP, u.String())
	if err != nil {
		return mcpbus.Errorf("fetch %s: %v", raw, err), nil
	}
	if len(text) > max {
		text = text[:max] + fmt.Sprintf("\n\n…(truncated; %d characters in all — ask with a larger max_chars for more)", len(text))
	}
	return mcpbus.Text(text), nil
}
