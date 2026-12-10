package client

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The in-memory window (docs/archive/CONCEPTS-愿景-2026-11.md §13.5): a session keeps only its most
// recent items in memory; older ones stay on the Hub and are read again on
// demand (HistoryOps). Without it a client following 20 streaming agents
// for hours grows without bound.
const (
	// MaxItems is how many conversation items a session keeps in memory.
	MaxItems = 200
	// trimSlack is how many more items are let in before trimming, so the
	// window is cut in batches rather than on every item.
	trimSlack = MaxItems / 4
	// MaxItemText caps one item's text (a streamed message, a thought):
	// the tail is kept, as the end of a message is what is being read.
	MaxItemText = 64 << 10
	// OlderItemID is the id of the notice that stands for the items the
	// window dropped; its text says how many there are.
	OlderItemID = "older"
)

// HistoryOps read a session's items that fell out of the in-memory window
// from the Hub.
type HistoryOps interface {
	// Older returns up to limit items that come before the item before
	// (an item id), oldest first.
	Older(ctx context.Context, sessionID, before string, limit int) ([]Item, error)
}

// capHead keeps the first MaxItemText bytes of s, on a rune boundary: for
// what is read from its start (a call's input, JSON).
func capHead(s string) string {
	if len(s) <= MaxItemText {
		return s
	}
	cut := MaxItemText
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…" // a copy: the whole of s is not kept
}

// capText keeps the last MaxItemText bytes of s, on a rune boundary.
func capText(s string) string {
	if len(s) <= MaxItemText {
		return s
	}
	cut := len(s) - MaxItemText
	for cut < len(s) && !utf8.RuneStart(s[cut]) {
		cut++
	}
	return "…" + s[cut:]
}

// trimWindow drops the oldest items when there are more than MaxItems
// (plus slack), copying the rest into a new array so the old one (and
// the text it holds) can be freed. It returns the items and how many it
// dropped.
func trimWindow(items []Item) ([]Item, int) {
	if len(items) <= MaxItems+trimSlack {
		return items, 0
	}
	n := len(items) - MaxItems
	return append(make([]Item, 0, MaxItems+trimSlack), items[n:]...), n
}

// olderNotice is the item standing for n dropped items.
func olderNotice(n int, first Item) Item {
	return Item{ID: OlderItemID, Kind: "notice", Time: first.Time,
		Text: fmt.Sprintf("%d earlier items are kept on the Hub, not in memory.", n)}
}

// itemSeq is the number in an item id ("i42" → 42), or -1.
func itemSeq(id string) int {
	i := strings.LastIndexFunc(id, func(r rune) bool { return r < '0' || r > '9' })
	n, err := strconv.Atoi(id[i+1:])
	if err != nil {
		return -1
	}
	return n
}
