package client

import (
	"encoding/base64"
	"math"
	"strings"
	"unicode/utf8"
)

// TokenSplit is input as the prompt cache split it: In is every input
// token, Read the part read from the cache (billed at about a tenth of
// input), Write the part written to it (1.25x input, 2x for the 1-hour
// cache), Fresh the rest; Hit is Read as a percentage of In. Every page
// that shows tokens (a session's context card and usage line, the
// routing log, an account's requests line) splits them so, so their
// numbers agree.
type TokenSplit struct {
	In, Read, Write, Fresh, Out int64
	Hit                         float64
}

// SplitTokens splits in (all input) by read and write, clamped so a
// count over-reported by an agent never gives more than all of it.
func SplitTokens(in, read, write, out int64) TokenSplit {
	s := TokenSplit{In: max(in, 0), Out: max(out, 0)}
	s.Read = max(0, min(read, s.In))
	s.Write = max(0, min(write, s.In-s.Read))
	s.Fresh = s.In - s.Read - s.Write
	if s.In > 0 {
		s.Hit = float64(s.Read) / float64(s.In) * 100
	}
	return s
}

// ContextBreakdown combines reported usage with estimates from the visible
// transcript. The percentages describe the relative share of its text buckets.
type ContextBreakdown struct {
	TokensIn, TokensOut, TokensCached int64
	TokensCacheWrite                  int64
	ContextUsed, ContextSize          int64
	CacheHitRate                      float64
	FreshInput                        int64 // input neither read from nor written to the cache

	UserTokens, AssistantTokens, ToolTokens, ThinkingTokens int64
	UserPct, AssistantPct, ToolPct, ThinkingPct             float64
	AttachmentBytes                                         int64 // known bytes from inline attachments
	ImageCount, FileCount                                   int
	TopDriver                                               string
}

// AnalyzeContext estimates how the visible transcript contributes to context usage.
func AnalyzeContext(d *SessionDetail) ContextBreakdown {
	if d == nil {
		return ContextBreakdown{}
	}
	a := d.Agent
	b := ContextBreakdown{
		TokensIn: a.TokensIn, TokensOut: a.TokensOut, TokensCached: a.TokensCached, TokensCacheWrite: a.TokensCacheWrite,
		ContextUsed: a.ContextUsed, ContextSize: a.ContextSize,
	}
	if b.TokensIn > 0 {
		s := SplitTokens(a.TokensIn, a.TokensCached, a.TokensCacheWrite, a.TokensOut)
		b.CacheHitRate, b.FreshInput = s.Hit, s.Fresh
	}
	for _, item := range d.Items {
		switch item.Kind {
		case "user":
			b.UserTokens += estimateTokens(item.Text)
		case "agent":
			b.AssistantTokens += estimateTokens(item.Text)
		case "thought":
			b.ThinkingTokens += estimateTokens(item.Text)
		}
		b.FileCount += len(item.Files)
		b.addImages(item.Images)
		if tool := item.Tool; tool != nil {
			b.ToolTokens += estimateTokens(tool.Input) + estimateTokens(tool.Output) + estimateTokens(tool.Diff)
			b.addImages(tool.Images)
		}
	}

	total := b.UserTokens + b.AssistantTokens + b.ToolTokens + b.ThinkingTokens
	if total == 0 {
		return b
	}
	buckets := [...]struct {
		driver string
		tokens *int64
		pct    *float64
	}{
		{"user", &b.UserTokens, &b.UserPct},
		{"assistant", &b.AssistantTokens, &b.AssistantPct},
		{"tools", &b.ToolTokens, &b.ToolPct},
		{"thinking", &b.ThinkingTokens, &b.ThinkingPct},
	}
	var largest, cumulative, allocated int64
	for _, bucket := range buckets {
		estimate := *bucket.tokens
		if estimate > largest {
			largest, b.TopDriver = estimate, bucket.driver
		}
		*bucket.pct = float64(estimate) / float64(total) * 100
		if b.ContextUsed > 0 {
			// Round cumulative shares so the displayed counts add up.
			cumulative += estimate
			scaled := b.ContextUsed
			if cumulative < total {
				scaled = int64(math.Round(float64(cumulative) / float64(total) * float64(b.ContextUsed)))
			}
			*bucket.tokens = scaled - allocated
			allocated = scaled
		}
	}
	return b
}

func estimateTokens(s string) int64 {
	return (int64(utf8.RuneCountInString(s)) + 2) / 3
}

func (b *ContextBreakdown) addImages(images []Attachment) {
	b.ImageCount += len(images)
	for _, image := range images {
		// Hash-backed images and file names carry no size in SessionDetail.
		if !strings.HasPrefix(image.URL, "data:") {
			continue
		}
		header, data, ok := strings.Cut(image.URL, ",")
		if !ok || !strings.HasSuffix(header, ";base64") {
			continue
		}
		encoded := strings.TrimRight(data, "=")
		b.AttachmentBytes += int64(base64.RawStdEncoding.DecodedLen(len(encoded)))
	}
}
