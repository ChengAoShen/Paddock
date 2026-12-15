package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/klauspost/compress/zstd"
)

// A message's content is its blocks as JSON. A large one is kept twice
// over in a smaller form (migration 17): body holds the whole JSON
// compressed with zstd, and content a stub of it for SQL to look into —
// the LIKE of short search terms and the attachment cleanup's look for
// image hashes. The stub keeps text, thinking and image sources whole,
// cuts tool names, tool input (kept as a JSON string then) and tool
// results to stubCut bytes, and leaves out ids, statuses and vendor blobs
// (signatures, encrypted reasoning, base64 image data). Nothing parses
// the stub back into a message.
// scanMessage reads body when there is one, so every reader gets the
// whole content back exactly as it was written.

// packFloor is the size of content JSON under which a row stays whole:
// small rows gain little and most rows are small.
const packFloor = 2048

// stubCut is how much of a tool's name, its input and a tool result the
// stub keeps: as much as the search index holds of a tool's name and
// input, so a short search term and a long one look in the same part of
// a tool call.
const stubCut = indexInputCap

var (
	zOnce sync.Once
	zEnc  *zstd.Encoder
	zDec  *zstd.Decoder
)

// zstdCodec is the codec of every body, made once and kept for the
// process's life: so it keeps little. A 1 MB window and the low-memory
// modes (a message is rarely larger; one that is compresses a little
// less): the default encoder alone held 16 MB of history for good, and
// the decoder one state for each core (docs/CODE.md, "Memory").
func zstdCodec() (*zstd.Encoder, *zstd.Decoder) {
	zOnce.Do(func() {
		zEnc, _ = zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedDefault), zstd.WithEncoderConcurrency(1),
			zstd.WithLowerEncoderMem(true), zstd.WithWindowSize(1<<20))
		zDec, _ = zstd.NewReader(nil, zstd.WithDecoderConcurrency(2), zstd.WithDecoderLowmem(true), zstd.WithDecoderMaxMemory(1<<30))
	})
	return zEnc, zDec
}

// packContent is what a message with blocks (whose JSON is full) stores:
// content, and body when it is kept compressed (nil when content is the
// whole JSON).
func packContent(blocks []Block, full string) (string, []byte) {
	if len(full) < packFloor {
		return full, nil
	}
	stub := mustJSON(stubBlocks(blocks))
	if len(stub) >= len(full) || !keepsHashes(full, stub) {
		return full, nil
	}
	enc, _ := zstdCodec()
	return stub, enc.EncodeAll([]byte(full), nil)
}

// unpackContent is the whole content JSON of a row.
func unpackContent(content string, body []byte) (string, error) {
	if len(body) == 0 {
		return content, nil
	}
	_, dec := zstdCodec()
	b, err := dec.DecodeAll(body, nil)
	if err != nil {
		return "", fmt.Errorf("message body: %w", err)
	}
	return string(b), nil
}

// stubBlocks is the stub of blocks (see above).
func stubBlocks(blocks []Block) []Block {
	out := make([]Block, len(blocks))
	for i, b := range blocks {
		b.Signature, b.Data, b.EncryptedContent = "", "", ""
		b.ID, b.ToolUseID, b.Status, b.Kind = "", "", "", ""
		switch b.Type {
		case "tool_use":
			b.Name = truncUTF8(b.Name, stubCut)
			if len(b.Input) > stubCut {
				cut, _ := json.Marshal(truncUTF8(string(b.Input), stubCut))
				b.Input = cut
			}
		case "tool_result":
			b.Content = truncUTF8(b.Content, stubCut)
		}
		if b.Source != nil {
			src := *b.Source
			src.Data = ""
			b.Source = &src
		}
		out[i] = b
	}
	return out
}

// keepsHashes reports whether the stub keeps what ReferencedHashes reads
// in the whole content: every 64-hex word of a row that says "hash"
// (SQL's LIKE, so in any case). A row whose stub would lose one stays
// whole.
func keepsHashes(full, stub string) bool {
	words := map[string]bool{}
	HexWords([]byte(full), words)
	if len(words) == 0 || !strings.Contains(strings.ToLower(full), "hash") {
		return true
	}
	if !strings.Contains(strings.ToLower(stub), "hash") {
		return false
	}
	kept := map[string]bool{}
	HexWords([]byte(stub), kept)
	for w := range words {
		if !kept[w] {
			return false
		}
	}
	return true
}

// packMessages packs the rows written before migration 17 and builds the
// search index again (its cap on tool input changed), a batch of rows at
// a time, in the migration's transaction.
func packMessages(tx *sql.Tx) error {
	if _, err := tx.Exec(`INSERT INTO message_fts(message_fts) VALUES('delete-all')`); err != nil {
		return err
	}
	type row struct {
		rowid   int64
		content string
	}
	var last int64
	for {
		rows, err := tx.Query(`SELECT rowid, content FROM messages WHERE rowid > ? ORDER BY rowid LIMIT 200`, last)
		if err != nil {
			return err
		}
		var batch []row
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.rowid, &r.content); err != nil {
				rows.Close()
				return err
			}
			batch = append(batch, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(batch) == 0 {
			break
		}
		for _, r := range batch {
			last = r.rowid
			var blocks []Block
			_ = json.Unmarshal([]byte(r.content), &blocks)
			if content, body := packContent(blocks, r.content); body != nil {
				if _, err := tx.Exec(`UPDATE messages SET content=?, body=? WHERE rowid=?`, content, body, r.rowid); err != nil {
					return err
				}
			}
			if text := IndexText(blocks); text != "" {
				if _, err := tx.Exec(`INSERT INTO message_fts(rowid, text) VALUES(?,?)`, r.rowid, text); err != nil {
					return err
				}
			}
		}
	}
	_, err := tx.Exec(`INSERT INTO message_fts(message_fts) VALUES('optimize')`)
	return err
}
