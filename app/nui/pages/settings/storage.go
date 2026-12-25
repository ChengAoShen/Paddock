package settings

import (
	"context"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

const storageKey = "housekeeping-storage"

// storage has two cards: what the Hub keeps on its disk (GET
// /v1/housekeeping/storage, with its limits and "Clean up now": the
// worktree folders' cleanup conditions apply (worktrees.go) and old
// temporary copies go at once, as the daily sweep does), and what this
// device keeps for itself (the workspaces it kept of paired Hubs, its
// temporary files). The Hub's only on a source whose Hub does it, once it
// has answered; this device's where the shell reports it.
func (p *page) storage() {
	if has[client.SettingsAPI](p) {
		p.hubStorage()
	}
	if ds, ok := p.App.Backend().(nui.DeviceStorage); ok {
		p.deviceStorage(ds)
	}
}

func (p *page) hubStorage() {
	d := load(p, storageKey, func(ctx context.Context, api client.SettingsAPI) (client.Storage, error) { return api.Storage(ctx) })
	// the Hub's disk, named: from another device "this machine" was wrong
	hub := func() string {
		if w := p.Workspace(); w != nil && w.Hub.Name != "" {
			return nui.MachineName(w.Hub.Name)
		}
		return nui.T("the Hub")
	}
	size := func(title, sub string, of func(u client.Storage) int64) {
		sizeRow(title, func() string { return sub }, func() int64 { return of(d.Value()) })
	}
	ui.Show(good(d), func() {
		group(nui.T("On the Hub"), func() {
			sizeRow(nui.T("Worktrees"), func() string { return nui.T("{0}, on {1}", d.Value().WorktreeCount, hub()) }, func() int64 { return d.Value().Worktrees })
			size(nui.T("Conversation logs"), nui.T("Compressed an hour after a conversation goes quiet"), func(u client.Storage) int64 { return u.Sessions })
			size(nui.T("Deliverables and attachments"), "", func(u client.Storage) int64 { return u.Deliverables })
			size(nui.T("Database"), nui.T("Conversations, teams and search"), func(u client.Storage) int64 { return u.Database })
			size(nui.T("Account sign-in folders"), nui.T("Conversations are kept with your own Claude Code and Codex; long prompt histories are compressed"), func(u client.Storage) int64 { return u.Accounts })
			size(nui.T("Browser"), nui.T("Sign-ins stay; caches are capped"), func(u client.Storage) int64 { return u.Browser })
			size(nui.T("Temporary files"), "", func(u client.Storage) int64 { return u.Temp })
			// A choice of one of the Hub's limits.
			limit := func(id, title, tip string, was func(u client.Storage) int, choices []int, label func(int) string, change func(n *int) client.StorageLimits) {
				at := choice[int]{p, "storage-" + id, func() int { return was(d.Value()) }}
				tipRow(title, tip, func() {
					numbers(at.get, at.was, choices, label, func(n int) {
						put(at, n, func(ctx context.Context, api client.SettingsAPI) error { return api.SetStorageLimits(ctx, change(&n)) }, storageKey)
					})
				})
			}
			limit("log-days", nui.T("Purge archived conversations after"),
				nui.T("An archived conversation that no agent runs is removed with its log after this long. Conversations that are not archived stay."),
				func(u client.Storage) int { return u.LogKeepDays }, []int{30, 90, 180, 365, 0}, dayLabel,
				func(n *int) client.StorageLimits { return client.StorageLimits{LogKeepDays: n} })
			limit("log-max", nui.T("Conversation logs at most"),
				nui.T("Past this size the oldest archived conversations are removed first, then the oldest finished ones. A conversation an agent runs is never removed."),
				func(u client.Storage) int { return u.LogMaxMB }, []int{1 << 10, 2 << 10, 5 << 10, 10 << 10, 20 << 10, 0}, sizeLabel,
				func(n *int) client.StorageLimits { return client.StorageLimits{LogMaxMB: n} })
			limit("att-max", nui.T("Attachments at most"),
				nui.T("Files no conversation names are removed after a week, and the oldest first past this size."),
				func(u client.Storage) int { return u.AttachmentsMaxMB }, []int{1 << 10, 2 << 10, 4 << 10, 10 << 10, 0}, sizeLabel,
				func(n *int) client.StorageLimits { return client.StorageLimits{AttachmentsMaxMB: n} })
			p.cleanNow()
		})
	})
}

// sizeRow is how much something takes.
func sizeRow(title string, sub func() string, bytes func() int64) {
	nui.SettingRow(title, sub, func() { nui.Faint(func() string { return nui.Bytes(bytes()) }) })
}

// cleanNow is the row of "Clean up now"; the button waits for one under
// way, whatever page is shown meanwhile.
func (p *page) cleanNow() {
	cleaning := nui.StateOf(p.App, "pages.settings.cleaning", func() *ui.Signal[bool] { return ui.NewSignal(false) })
	title := nui.T("Clean up now")
	tipRow(nui.T("Free up space"), nui.T("Checks the worktree folders' cleanup conditions now, removes temporary files older than a week and applies the limits above. Paddock also does this by itself."), func() {
		nui.Btn(func() string {
			if cleaning.Get() {
				return nui.T("Cleaning up…")
			}
			return title
		}, "", nui.BtnDefault, nui.BtnSm).Disabled(cleaning).OnClick(func() {
			cleaning.Set(true)
			var res client.CleanupResult
			p.App.DoErr(func(ctx context.Context, src client.Source) (err error) {
				api, ok := src.(client.SettingsAPI)
				if !ok {
					return client.ErrUnsupported
				}
				res, err = api.CleanUp(ctx)
				return err
			}, func(err error) {
				cleaning.Set(false)
				if err == nil {
					p.App.Toast(cleanupSummary(res))
				}
				p.App.Reload(storageKey)
			})
		})
	})
}

// cleanupSummary says what "Clean up now" freed, in one line.
func cleanupSummary(r client.CleanupResult) string {
	var parts []string
	if n := r.Caches.Conversations; n > 0 {
		parts = append(parts, nui.T("{0} old conversations", n))
	}
	if n := r.Caches.Attachments; n > 0 {
		parts = append(parts, nui.T("{0} attachments", n))
	}
	if n := len(r.Worktrees) + len(r.Orphans); n > 0 {
		parts = append(parts, nui.T("{0} worktrees", n))
	}
	if n := r.TempFiles; n > 0 {
		parts = append(parts, nui.T("{0} temporary files", n))
	}
	freed := r.Freed()
	if freed <= 0 && len(parts) == 0 {
		return nui.T("Nothing to clean up: everything is within the limits.")
	}
	line := nui.T("Cleaned up: {0} freed.", nui.Bytes(freed))
	if len(parts) > 0 {
		line += " " + nui.T("Removed {0}.", strings.Join(parts, nui.T(", ")))
	}
	return line
}

// deviceStorage is what this device keeps for itself: the Hubs' workspaces
// kept to show at once, and temporary files.
func (p *page) deviceStorage(ds nui.DeviceStorage) {
	use := ui.NewSignal(ds.DeviceUse())
	group(nui.T("On this device"), func() {
		sizeRow(nui.T("Kept Hub workspaces"), func() string { return nui.T("{0} Hubs", use.Get().Hubs) }, func() int64 { return use.Get().Workspaces })
		sizeRow(nui.T("Temporary files"), func() string { return "" }, func() int64 { return use.Get().Temp })
		tipRow(nui.T("Clear this device's cache"),
			nui.T("Deletes the workspaces kept to show at once and old temporary files. Hubs stay paired; they are read again the next time. Those of Hubs you forgot, or not used for 30 days, go by themselves."),
			func() {
				nui.Btn(nui.T("Clear"), "", nui.BtnDefault, nui.BtnSm).OnClick(func() {
					ds.ClearDeviceCache()
					use.Set(ds.DeviceUse())
				})
			})
	})
}

func dayLabel(n int) string {
	if n == 0 {
		return nui.T("Never")
	}
	return nui.T("{0} days", n)
}

// sizeLabel is a limit in MB as the card shows it; 0 is none. A limit
// that is not whole gigabytes (set by hand in the Hub's settings) shows
// as it is: 512 MB, 1.5 GB.
func sizeLabel(mb int) string {
	switch {
	case mb <= 0:
		return nui.T("No limit")
	case mb%1024 == 0:
		return nui.T("{0} GB", mb>>10)
	case mb < 1024:
		return nui.T("{0} MB", mb)
	}
	return nui.T("{0} GB", strconv.FormatFloat(float64(mb)/1024, 'f', 1, 64))
}
