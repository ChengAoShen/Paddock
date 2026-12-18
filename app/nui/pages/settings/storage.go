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
func storage(c *ui.Context, p *nui.Page) {
	hubStorage(c, p)
	deviceStorage(c, p)
}

func hubStorage(c *ui.Context, p *nui.Page) {
	if _, ok := p.App.Backend().Source().(client.SettingsAPI); !ok {
		return
	}
	d := nui.Load(p.App, storageKey, func(ctx context.Context, s client.Source) (client.Storage, error) {
		hk, ok := s.(client.SettingsAPI)
		if !ok {
			return client.Storage{}, client.ErrUnsupported
		}
		return hk.Storage(ctx)
	})
	if !d.Ready || d.Err != nil {
		return
	}
	u := d.Value
	// the Hub's disk, named: from another device "this machine" was wrong
	hub := nui.T("the Hub")
	if w := p.Workspace(); w != nil && w.Hub.Name != "" {
		hub = nui.MachineName(w.Hub.Name)
	}
	group(c, nui.T("On the Hub"), func() {
		nui.SettingRow(c, nui.T("Worktrees"), nui.T("{0}, on {1}", u.WorktreeCount, hub), func() { nui.Faint(c, nui.Bytes(u.Worktrees)) })
		nui.SettingRow(c, nui.T("Conversation logs"), nui.T("Compressed an hour after a conversation goes quiet"), func() { nui.Faint(c, nui.Bytes(u.Sessions)) })
		nui.SettingRow(c, nui.T("Deliverables and attachments"), "", func() { nui.Faint(c, nui.Bytes(u.Deliverables)) })
		nui.SettingRow(c, nui.T("Database"), nui.T("Conversations, teams and search"), func() { nui.Faint(c, nui.Bytes(u.Database)) })
		nui.SettingRow(c, nui.T("Account sign-in folders"), nui.T("Conversations are kept with your own Claude Code and Codex; long prompt histories are compressed"), func() { nui.Faint(c, nui.Bytes(u.Accounts)) })
		nui.SettingRow(c, nui.T("Browser"), nui.T("Sign-ins stay; caches are capped"), func() { nui.Faint(c, nui.Bytes(u.Browser)) })
		nui.SettingRow(c, nui.T("Temporary files"), "", func() { nui.Faint(c, nui.Bytes(u.Temp)) })
		limitRow(c, p, "log-days", nui.T("Purge archived conversations after"),
			nui.T("An archived conversation that no agent runs is removed with its log after this long. Conversations that are not archived stay."),
			u.LogKeepDays, []int{30, 90, 180, 365, 0}, dayLabel,
			func(n int) client.StorageLimits { return client.StorageLimits{LogKeepDays: &n} })
		limitRow(c, p, "log-max", nui.T("Conversation logs at most"),
			nui.T("Past this size the oldest archived conversations are removed first, then the oldest finished ones. A conversation an agent runs is never removed."),
			u.LogMaxMB, []int{1 << 10, 2 << 10, 5 << 10, 10 << 10, 20 << 10, 0}, sizeLabel,
			func(n int) client.StorageLimits { return client.StorageLimits{LogMaxMB: &n} })
		limitRow(c, p, "att-max", nui.T("Attachments at most"),
			nui.T("Files no conversation names are removed after a week, and the oldest first past this size."),
			u.AttachmentsMaxMB, []int{1 << 10, 2 << 10, 4 << 10, 10 << 10, 0}, sizeLabel,
			func(n int) client.StorageLimits { return client.StorageLimits{AttachmentsMaxMB: &n} })
		tipRow(c, nui.T("Clean up now"),
			nui.T("Checks the worktree folders' cleanup conditions now, removes temporary files older than a week and applies the limits above. Paddock also does this by itself."),
			func() {
				label := nui.T("Clean up now")
				if cleaning {
					label = nui.T("Cleaning up…")
				}
				if nui.Btn(c, label, "", nui.BtnDefault, nui.BtnSm).Disabled(cleaning).Clicked() {
					cleaning = true
					var res client.CleanupResult
					p.App.DoErr(func(ctx context.Context, s client.Source) error {
						hk, ok := s.(client.SettingsAPI)
						if !ok {
							return client.ErrUnsupported
						}
						var err error
						res, err = hk.CleanUp(ctx)
						return err
					}, func(err error) {
						cleaning = false
						if err == nil {
							p.App.Toast(cleanupSummary(res))
						}
						p.App.Reload(storageKey)
					})
				}
			})
	})
}

// cleaning: a "Clean up now" is under way (the button waits for it).
var cleaning bool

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
func deviceStorage(c *ui.Context, p *nui.Page) {
	ds, ok := p.App.Backend().(nui.DeviceStorage)
	if !ok {
		return
	}
	u := ds.DeviceUse()
	group(c, nui.T("On this device"), func() {
		nui.SettingRow(c, nui.T("Kept Hub workspaces"), nui.T("{0} Hubs", u.Hubs), func() { nui.Faint(c, nui.Bytes(u.Workspaces)) })
		nui.SettingRow(c, nui.T("Temporary files"), "", func() { nui.Faint(c, nui.Bytes(u.Temp)) })
		tipRow(c, nui.T("Clear this device's cache"),
			nui.T("Deletes the workspaces kept to show at once and old temporary files. Hubs stay paired; they are read again the next time. Those of Hubs you forgot, or not used for 30 days, go by themselves."),
			func() {
				if nui.Btn(c, nui.T("Clear"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
					ds.ClearDeviceCache()
					p.App.Reload(storageKey)
				}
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

// limitRow is a row with a choice of one of the Hub's limits.
func limitRow(c *ui.Context, p *nui.Page, id, title, tip string, was int, choices []int, label func(int) string, change func(int) client.StorageLimits) {
	tipRow(c, title, tip, func() {
		key := "storage-" + id
		cur := nui.Chosen(p.App, key, strconv.Itoa(was))
		var opts []nui.Option
		known := false
		for _, n := range choices {
			opts = append(opts, nui.Option{Value: strconv.Itoa(n), Label: label(n)})
			known = known || n == was
		}
		if !known {
			opts = append(opts, nui.Option{Value: strconv.Itoa(was), Label: label(was)})
		}
		if nui.Dropdown(c, &cur, opts, nui.DropdownOpts{}).Changed() {
			n, _ := strconv.Atoi(cur)
			done := nui.Choose(p.App, key, strconv.Itoa(was), cur)
			p.App.DoErr(func(ctx context.Context, s client.Source) error {
				hk, ok := s.(client.SettingsAPI)
				if !ok {
					return client.ErrUnsupported
				}
				return hk.SetStorageLimits(ctx, change(n))
			}, func(err error) {
				done(err)
				p.App.Reload(storageKey)
			})
		}
	})
}
