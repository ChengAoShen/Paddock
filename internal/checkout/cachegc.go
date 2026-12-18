package checkout

import (
	"context"
	"errors"
	"io"
	"os"
	"paddock/internal/team"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/store"
	"paddock/internal/tempfiles"
)

// What Paddock keeps on the Hub's disk has limits (the daily housekeeping
// and "Clean up now" apply them; Settings › Storage sets them):
//
//   - Conversation logs (sessions/<id>, sealed as events.jsonl.zst): an
//     archived conversation that no agent runs is purged (its record, its
//     folder) once it has been archived LogKeepDays. While the folder is
//     over LogMaxMB the oldest archived ones go first, then the oldest
//     finished ones that are not archived (a team's together, once none
//     of it runs). One an agent runs, one on another machine, or one used
//     in the last hour is never taken; a deleted one is purged by its own
//     timer. Their rows leave the database too, and its freed pages go
//     back to the disk (below).
//   - Attachments: a file no message, bus message, deliverable or event log
//     names is removed after attachmentGrace; and the oldest of those go
//     while the folder is over AttachmentsMaxMB. Files something names stay.
//   - The database (paddock.db): the pages its deletes freed go back to the
//     disk (store.Reclaim, an incremental vacuum) after the two above.
const (
	attachmentGrace = 7 * 24 * time.Hour
	attachmentFloor = 24 * time.Hour // the cap never takes one younger than this
)

// CacheResult is what the cache cleanup removed.
type CacheResult struct {
	Conversations int   `json:"conversations,omitempty"`
	Attachments   int   `json:"attachments,omitempty"`
	Bytes         int64 `json:"bytes,omitempty"`
	// Database is the bytes paddock.db gave back to the disk (its free
	// pages, store.Reclaim), counted in Bytes too.
	Database int64 `json:"database,omitempty"`
}

// cleanCaches applies the limits at now.
func (svc *Svc) cleanCaches(ctx context.Context, now time.Time) CacheResult {
	h := svc.h
	set := h.ReclaimSettingsNow()
	var out CacheResult
	n, b := svc.cleanConversationLogs(ctx, now, set)
	out.Conversations, out.Bytes = n, b
	an, ab := svc.cleanAttachments(now, set)
	out.Attachments, out.Bytes = an, out.Bytes+ab
	if freed, err := h.Store().Reclaim(); err != nil {
		h.Log().Warn("reclaim database pages", "err", err)
	} else {
		out.Database, out.Bytes = freed, out.Bytes+freed
	}
	return out
}

// cleanConversationLogs purges the archived finished conversations past
// LogKeepDays, then the oldest of them while sessions/ is over LogMaxMB.
func (svc *Svc) cleanConversationLogs(ctx context.Context, now time.Time, set team.ReclaimSettings) (int, int64) {
	h := svc.h
	dir := filepath.Join(h.Options().Home, "sessions")
	var ids []string
	if days := set.LogDays(); days > 0 {
		old, err := h.Store().ArchivedBefore(now.AddDate(0, 0, -days))
		if err != nil {
			return 0, 0
		}
		ids = svc.finished(old)
	}
	max := int64(set.LogCapMB()) << 20
	if max > 0 {
		used := tempfiles.Size(dir)
		for _, id := range ids {
			used -= tempfiles.Size(filepath.Join(dir, id))
		}
		if used > max {
			all, err := h.Store().ArchivedBefore(now.Add(time.Minute)) // oldest first
			if err == nil {
				for _, id := range svc.finished(all) {
					if used <= max {
						break
					}
					if slices.Contains(ids, id) {
						continue
					}
					used -= tempfiles.Size(filepath.Join(dir, id))
					ids = append(ids, id)
				}
			}
		}
		// Still over: the oldest finished conversations that are not
		// archived, a team's all together once none of it runs. One that
		// runs, or works on another machine, is never taken.
		if used > max {
			for _, group := range svc.oldestFinished(now) {
				if used <= max {
					break
				}
				for _, id := range group {
					if !slices.Contains(ids, id) {
						used -= tempfiles.Size(filepath.Join(dir, id))
						ids = append(ids, id)
					}
				}
			}
		}
	}
	if len(ids) == 0 {
		return 0, 0
	}
	var freed int64
	for _, id := range ids {
		freed += tempfiles.Size(filepath.Join(dir, id))
	}
	if err := h.Purge(ctx, ids); err != nil {
		h.Log().Warn("clean conversation logs", "err", err)
		return 0, 0
	}
	h.Log().Info("housekeeping: purged archived conversations", "count", len(ids), "bytes", freed)
	return len(ids), freed
}

// oldestFinished are the conversations not archived whose agents are all
// over (finished), oldest first: a solo conversation alone, a team's
// conversations together (by the newest of them). Residents (the
// secretary, an advisor) and side threads are not taken; a side thread
// goes with its conversation (Purge).
func (svc *Svc) oldestFinished(now time.Time) [][]string {
	rows, err := svc.h.Store().Sessions()
	if err != nil {
		return nil
	}
	type unit struct {
		ids  []string
		last time.Time
		live bool
	}
	units := map[string]*unit{}
	var order []string
	for _, x := range rows {
		key := x.Team
		if key == "" {
			if x.Kind != store.KindAgent || x.Parent != "" {
				continue
			}
			key = "s:" + x.ID
		}
		u := units[key]
		if u == nil {
			u = &unit{}
			units[key] = u
			order = append(order, key)
		}
		if x.Updated.After(u.last) {
			u.last = x.Updated
		}
		if x.Kind != store.KindAgent {
			continue // a team's sub-agent rows and the like have no log of their own to weigh
		}
		if len(svc.finished([]string{x.ID})) == 0 || now.Sub(x.Updated) < time.Hour {
			u.live = true // it runs, is another machine's, or was just used
		}
		u.ids = append(u.ids, x.ID)
	}
	slices.SortStableFunc(order, func(a, b string) int { return units[a].last.Compare(units[b].last) })
	var out [][]string
	for _, k := range order {
		if u := units[k]; !u.live && len(u.ids) > 0 {
			out = append(out, u.ids)
		}
	}
	return out
}

// finished keeps the ids no agent runs (a node's sessions are left to it).
func (svc *Svc) finished(ids []string) []string {
	h := svc.h
	var out []string
	for _, id := range ids {
		meta, err := h.Manager().Session(id)
		if err == nil {
			if meta.Node != "" {
				continue
			}
			switch meta.Status {
			case agentd.StatusStopped, agentd.StatusExited, agentd.StatusError:
			default:
				continue
			}
		}
		out = append(out, id)
	}
	return out
}

// cleanAttachments removes the attachment files nothing names, as above.
func (svc *Svc) cleanAttachments(now time.Time, set team.ReclaimSettings) (int, int64) {
	h := svc.h
	dir := filepath.Join(h.Options().Home, "attachments")
	ents, err := os.ReadDir(dir)
	if err != nil {
		return 0, 0
	}
	named, err := h.Store().ReferencedHashes()
	if err != nil {
		h.Log().Warn("clean attachments", "err", err)
		return 0, 0
	}
	if err := namedInLogs(filepath.Join(h.Options().Home, "sessions"), named); err != nil {
		h.Log().Warn("clean attachments", "err", err)
		return 0, 0
	}
	type file struct {
		path string
		size int64
		mod  time.Time
	}
	var total int64
	var loose []file
	for _, e := range ents {
		if !e.Type().IsRegular() {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		total += fi.Size()
		name := e.Name()
		hash := name
		if i := len(name) - len(filepath.Ext(name)); i > 0 {
			hash = name[:i]
		}
		if len(hash) == 64 && !named[hash] {
			loose = append(loose, file{filepath.Join(dir, name), fi.Size(), fi.ModTime()})
		}
	}
	slices.SortFunc(loose, func(a, b file) int { return a.mod.Compare(b.mod) })
	max := int64(set.AttachmentsCapMB()) << 20
	n, freed := 0, int64(0)
	for _, f := range loose {
		age := now.Sub(f.mod)
		over := max > 0 && total > max && age >= attachmentFloor
		if age < attachmentGrace && !over {
			continue
		}
		if os.Remove(f.path) == nil {
			n++
			freed += f.size
			total -= f.size
		}
	}
	// the scaled copies of attachments gone (agentd.Attachments.Scaled)
	scaled := filepath.Join(dir, "scaled")
	if ents, err := os.ReadDir(scaled); err == nil {
		for _, e := range ents {
			hash, _, _ := strings.Cut(e.Name(), "-")
			if m, _ := filepath.Glob(filepath.Join(dir, hash+".*")); len(m) > 0 {
				continue
			}
			if fi, err := e.Info(); err == nil && os.Remove(filepath.Join(scaled, e.Name())) == nil {
				freed += fi.Size()
			}
		}
	}
	if n > 0 {
		h.Log().Info("housekeeping: removed attachments nothing names", "count", n, "bytes", freed)
	}
	return n, freed
}

// namedInLogs adds the hashes the event logs and metadata of sessions/<id>
// name.
func namedInLogs(sessions string, into map[string]bool) error {
	ents, err := os.ReadDir(sessions)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(sessions, e.Name())
		// the log: its sealed archive, a seal in progress and the tail
		if err := agentd.ReadLogText(dir, func(r io.Reader) error { return hexWordsIn(r, into) }); err != nil {
			return err
		}
		if f, err := os.Open(filepath.Join(dir, "meta.json")); err == nil {
			err = hexWordsIn(f, into)
			f.Close()
			if err != nil {
				return err
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// hexWordsIn adds the 64-hex words of r, read in pieces.
func hexWordsIn(f io.Reader, into map[string]bool) error {
	buf := make([]byte, 1<<20)
	var tail []byte // a word that may go on in the next piece
	for {
		n, err := f.Read(buf)
		if n > 0 {
			chunk := append(tail, buf[:n]...)
			// keep the trailing hex run for the next piece
			cut := len(chunk)
			for cut > 0 && isHex(chunk[cut-1]) {
				cut--
			}
			store.HexWords(chunk[:cut], into)
			tail = append([]byte(nil), chunk[cut:]...)
			if len(tail) > 64 {
				tail = tail[:0] // longer than a hash: no word
			}
		}
		if err == io.EOF {
			store.HexWords(tail, into)
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func isHex(c byte) bool { return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' }
