package gateway

import (
	"encoding/json"
	"regexp"
)

// foreignReasoning is a Responses upstream refusing reasoning another
// account sealed: once a conversation moves from one ChatGPT account to
// another (the first used up), its history still carries the first's
// encrypted reasoning, and the second answers 400 invalid_encrypted_content
// "The encrypted content for item rs_… could not be verified" — on every
// later turn too, the conversation stuck. Words as magpie reads them
// (affinity.go foreignReasoning, #3887).
var foreignReasoning = regexp.MustCompile(`(?i)invalid_encrypted_content|invalid[ _]encrypted[ _](summary|content)|encrypted[ _]content.{0,80}could not be (verified|decrypted)|could not (decrypt|verify).{0,40}encrypted[ _]content`)

// withoutSeals is a Responses request without what another account
// sealed: its reasoning items, and the sealed copy (encrypted_content) of
// any other item but a compaction, whose seal is all there is of it. What
// was said and done stays (magpie's withoutSeals). False when nothing was
// sealed.
func withoutSeals(body []byte) ([]byte, bool) {
	var q map[string]json.RawMessage
	if json.Unmarshal(body, &q) != nil {
		return nil, false
	}
	var items []map[string]json.RawMessage
	if json.Unmarshal(q["input"], &items) != nil {
		return nil, false
	}
	kept, changed := items[:0:0], false
	for _, it := range items {
		var typ string
		_ = json.Unmarshal(it["type"], &typ)
		if typ == "reasoning" {
			changed = true
			continue
		}
		if _, sealed := it["encrypted_content"]; sealed && typ != "compaction" {
			delete(it, "encrypted_content")
			changed = true
		}
		kept = append(kept, it)
	}
	if !changed {
		return nil, false
	}
	q["input"], _ = json.Marshal(kept)
	b, err := json.Marshal(q)
	return b, err == nil
}
