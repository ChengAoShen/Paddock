package settings

import (
	"context"
	"errors"
	"slices"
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

const (
	idleKey     = "reclaim-idle"
	switchesKey = "hub-switches"
)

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

// numbers is a dropdown of numbers in words; the one kept is offered too
// when it is none of choices.
func numbers(at, was func() int, choices []int, label func(int) string, set func(int)) {
	numbersIn(nui.DropdownOpts{}, at, was, choices, label, set)
}

func numbersIn(o nui.DropdownOpts, at, was func() int, choices []int, label func(int) string, set func(int)) {
	nui.Dropdown(func() string { return strconv.Itoa(at()) }, func() []nui.Option {
		list := choices
		if n := was(); !slices.Contains(list, n) {
			list = append(slices.Clone(list), n)
		}
		var out []nui.Option
		for _, n := range list {
			out = append(out, nui.Option{Value: strconv.Itoa(n), Label: label(n)})
		}
		return out
	}, o, func(v string) {
		n, _ := strconv.Atoi(v)
		set(n)
	})
}

// teams is the Hub's handling of idle agents: how long an agent stays
// idle before it sleeps (GET/PUT /v1/reclaim), and the auto-merge switch.
// Only on a source whose Hub does it, and once it has answered.
func (p *page) teams() {
	if !has[client.SettingsAPI](p) {
		return
	}
	d := load(p, idleKey, func(ctx context.Context, api client.SettingsAPI) (int, error) { return api.IdleMinutes(ctx) })
	at := choice[int]{p, idleKey, d.Value}
	ui.Show(func() bool { v := d.Get(); return v.Ready && (v.Err == nil || !oldHubErr(v.Err)) }, func() {
		group("", func() {
			tipRow(nui.T("Sleep an agent after it is idle for"), nui.T("An idle agent's process stops and its conversation stays; a message wakes it. Never while it works, waits on an answer or has work out. The Secretary Bot stays on."), func() {
				ui.Show(good(d), func() {
					numbers(at.get, at.was, idleChoices, idleLabel, func(n int) {
						put(at, n, func(ctx context.Context, api client.SettingsAPI) error { return api.SetIdleMinutes(ctx, n) }, idleKey)
					})
				}, func() { nui.Faint(nui.T("Shown once the Hub answers.")) })
			})
			p.autoMerge()
		})
	})
}

// autoMerge is the Hub's auto-merge switch: a member's branch merged into
// its lead's when it is done (GET/PUT /v1/reclaim). Auto-clean is in the
// worktree folders' card (worktrees.go). Only with full permission, once
// the Hub has answered.
func (p *page) autoMerge() {
	d := load(p, switchesKey, func(ctx context.Context, api client.SettingsAPI) (client.HubSwitches, error) {
		return api.HubSwitches(ctx)
	})
	at := choice[bool]{p, switchesKey + ":merge", func() bool { return d.Value().AutoMerge }}
	ui.Show(func() bool { return nui.Can(p.Workspace(), "full") && good(d)() }, func() {
		label := nui.T("Merge members' branches into their lead's when done")
		tipRow(label, nui.T("A member's finished work joins its lead's branch by itself; on a conflict the lead is told."), func() {
			nui.Toggle(at.get, func(on bool) {
				put(at, on, func(ctx context.Context, api client.SettingsAPI) error { return api.SetHubSwitches(ctx, &on, nil) }, switchesKey)
			}).Label(label)
		})
	})
}
