package settings

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// oldHubErr: the Hub has no such route (a Paddock older than this app's),
// or the source has no such thing at all.
func oldHubErr(err error) bool {
	if errors.Is(err, client.ErrUnsupported) || errors.Is(err, client.ErrOldHub) {
		return true
	}
	s := err.Error()
	return strings.Contains(s, "404") || strings.Contains(s, "405") || strings.Contains(s, "not supported")
}

const idleKey = "reclaim-idle"

// idleChoices are the idle times offered, in minutes (0: never).
var idleChoices = []int{15, 30, 60, 120, 0}

func idleLabel(n int) string {
	switch {
	case n == 0:
		return nui.T("Never")
	case n == 60:
		return nui.T("1 hour")
	case n%60 == 0:
		return nui.T("{0} hours", n/60)
	}
	return nui.T("{0} min", n)
}

// teams is the Hub's handling of idle agents: how long an agent stays
// idle before it sleeps (GET/PUT /v1/reclaim). Only on a source
// whose Hub does it, and once it has answered.
func teams(c *ui.Context, p *nui.Page) {
	if _, ok := p.App.Backend().Source().(client.SettingsAPI); !ok {
		return
	}
	d := nui.Load(p.App, idleKey, func(ctx context.Context, s client.Source) (int, error) {
		is, ok := s.(client.SettingsAPI)
		if !ok {
			return 0, client.ErrUnsupported
		}
		return is.IdleMinutes(ctx)
	})
	if !d.Ready || (d.Err != nil && oldHubErr(d.Err)) {
		return
	}
	group(c, "", func() {
		tipRow(c, nui.T("Sleep an agent after it is idle for"), nui.T("An idle agent's process stops and its conversation stays; a message wakes it. Never while it works, waits on an answer or has work out. The Secretary Bot stays on."), func() {
			if d.Err != nil {
				nui.Faint(c, nui.T("Shown once the Hub answers."))
				return
			}
			was := strconv.Itoa(d.Value)
			cur := nui.Chosen(p.App, idleKey, was)
			var opts []nui.Option
			known := false
			for _, n := range idleChoices {
				opts = append(opts, nui.Option{Value: strconv.Itoa(n), Label: idleLabel(n)})
				known = known || n == d.Value
			}
			if !known {
				opts = append(opts, nui.Option{Value: cur, Label: idleLabel(d.Value)})
			}
			if nui.Dropdown(c, &cur, opts, nui.DropdownOpts{}).Changed() {
				n, _ := strconv.Atoi(cur)
				done := nui.Choose(p.App, idleKey, was, cur)
				p.App.DoErr(func(ctx context.Context, s client.Source) error {
					is, ok := s.(client.SettingsAPI)
					if !ok {
						return client.ErrUnsupported
					}
					return is.SetIdleMinutes(ctx, n)
				}, func(err error) {
					done(err)
					p.App.Reload(idleKey)
				})
			}
		})
		if p.App.CanReclaimMembers() && nui.Can(p.Workspace(), "full") {
			idleN := nui.IdleSleepableCount(p.Workspace())
			label := nui.T("Sleep all idle")
			if idleN > 0 {
				label = nui.T("Sleep {0} idle", idleN)
			}
			tipRow(c, nui.T("Sleep idle members now"), nui.T("Stops idle background team processes across all projects while keeping conversations and branches."), func() {
				if nui.Btn(c, label, "moon", nui.BtnDefault, nui.BtnSm).Clicked() {
					p.App.SleepAllIdle()
				}
			})
		}
		autoRows(c, p) // automerge.go
	})
}
