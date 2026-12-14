package translate

import "encoding/json"

// Usage as each wire counts it, read into the hub's (Anthropic's) terms:
// InputTokens is the part of the prompt neither read from the cache nor
// written to it (magpie's chat.go cUsage.counted, responses.go
// rUsage.usage, ir.go promptCount).

// Hub is a Chat usage in the hub's terms. prompt_tokens takes in what was
// read from the cache and written to it (OpenAI's way, and every other
// vendor's but a relay's in Anthropic's names that counts less than its
// cache); the read is the details' cached_tokens, else DeepSeek's
// prompt_cache_hit_tokens, a top-level cached_tokens or num_cached_tokens.
func (u ChatUsage) Hub() Usage {
	out := Usage{OutputTokens: u.CompletionTokens}
	read, write := 0, 0
	if d := u.PromptTokensDetails; d != nil {
		read, write = d.CachedTokens, d.CacheWriteTokens
	}
	for _, n := range []int{u.PromptCacheHitTokens, u.CachedTokens, u.NumCachedTokens} {
		if read == 0 {
			read = n
		}
	}
	whole := true
	if read == 0 && write == 0 {
		read, write = u.CacheReadInputTokens, u.CacheCreationInputTokens
		// Anthropic's names, and less than they come to: counted as
		// Anthropic counts, only what was neither read nor written
		whole = u.PromptTokens >= read+write
	}
	out.InputTokens = u.PromptTokens
	if whole {
		out.InputTokens = max(u.PromptTokens-read-write, 0)
	}
	out.CacheReadInputTokens, out.CacheCreationInputTokens = read, write
	return out
}

// Hub is a Responses usage in the hub's terms: input_tokens is the whole
// prompt, what was read from the cache and what was written to it among it.
func (u RespUsage) Hub() Usage {
	out := Usage{InputTokens: u.InputTokens, OutputTokens: u.OutputTokens}
	if d := u.InputTokensDetails; d != nil {
		out.CacheReadInputTokens, out.CacheCreationInputTokens = d.CachedTokens, d.CacheWriteTokens
		out.InputTokens = max(u.InputTokens-d.CachedTokens-d.CacheWriteTokens, 0)
	}
	return out
}

// PromptCount is a stream's prompt as one count, for a wire whose prompt
// count takes in the cache (Chat's prompt_tokens) when its chunks count it
// more than once. A chunk naming the prompt but not its cache, after one
// that named both, left the input the whole prompt beside the cache read
// still held from before: the cache counted twice. So the prompt, the
// cache read and the cache write are each the last a chunk named, and the
// input is what they leave (magpie's promptCount).
type PromptCount struct{ prompt, read, write int }

// Fit is u, one chunk's usage (Hub), with its prompt counts the stream's
// so far; named says the chunk counted the prompt.
func (p *PromptCount) Fit(u Usage, named bool) Usage {
	if named {
		p.prompt = u.InputTokens + u.CacheReadInputTokens + u.CacheCreationInputTokens
	}
	if u.CacheReadInputTokens > 0 {
		p.read = u.CacheReadInputTokens
	}
	if u.CacheCreationInputTokens > 0 {
		p.write = u.CacheCreationInputTokens
	}
	u.InputTokens = max(p.prompt-p.read-p.write, 0)
	u.CacheReadInputTokens, u.CacheCreationInputTokens = p.read, p.write
	return u
}

// StreamUsage is the usage of a stream relayed as it came, read event by
// event (PeekUsage), Chat's prompt counted once (PromptCount).
type StreamUsage struct {
	Usage Usage
	pc    PromptCount
}

// Add reads one raw event of format.
func (s *StreamUsage) Add(format string, data []byte) {
	if format != "chat" {
		if u, ok := PeekUsage(format, data); ok {
			mergeUsage(&s.Usage, u)
		}
		return
	}
	var ch ChatChunk
	if json.Unmarshal(data, &ch) != nil || ch.Usage == nil {
		return
	}
	u := s.pc.Fit(ch.Usage.Hub(), ch.Usage.PromptTokens > 0)
	s.Usage.InputTokens, s.Usage.CacheReadInputTokens, s.Usage.CacheCreationInputTokens = u.InputTokens, u.CacheReadInputTokens, u.CacheCreationInputTokens
	if u.OutputTokens > 0 {
		s.Usage.OutputTokens = u.OutputTokens
	}
}
