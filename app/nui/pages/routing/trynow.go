package routing

import (
	"context"
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// try is what a dry run asks; n counts the presses: each asks the Hub
// again.
type try struct {
	ref, harness, role string
	n                  int
}

// tryNow is 现在试一次 (SPEC §7): the Hub's own router says, for the saved
// group, which candidate it would pick now and why each other one is
// skipped or waits (gateway.TryForHarness, nothing sent). A new group is
// tried once saved.
func (d *drawer) tryNow() {
	nui.SectLabel(nui.T("Try it now"))
	if d.id == "" {
		nui.Faint(nui.T("Save the group first, then try it"))
		return
	}
	harness, role, tries := ui.NewSignal("codex"), ui.NewSignal(""), ui.NewSignal(0)
	choose := func(sig *ui.Signal[string]) func(string) {
		return func(v string) {
			sig.Set(v)
			tries.Set(max(tries.Peek(), 1))
		}
	}
	kit.Row().Style(s.Wrap(true)).Children(func() {
		nui.Btn(nui.T("See who it would pick now"), "", nui.BtnDefault, nui.BtnSm).OnClick(func() { tries.Set(tries.Peek() + 1) })
		nui.Seg(harness.Get, nui.Opts("codex", "Codex", "claude", "Claude", "antigravity", "Antigravity"), choose(harness))
	})
	// As one it is the default for: group/auto asked, as the gateway would
	// send it here.
	as := func() string {
		if slices.Contains(d.get().defaultFor, role.Get()) {
			return role.Get()
		}
		return ""
	}
	ui.DynamicOn(func() string { return strings.Join(d.get().defaultFor, ",") }, func(roles string) {
		if roles == "" {
			return
		}
		opts := []string{"", nui.T("This group")}
		for _, r := range defaultRoles() {
			if slices.Contains(strings.Split(roles, ","), r[0]) {
				opts = append(opts, r[0], nui.T("group/auto from {0}", nui.T(r[1])))
			}
		}
		nui.Seg(as, nui.Opts(opts...), choose(role))
	})
	ui.DynamicOn(func() try {
		t := try{ref: "group/" + d.id, harness: harness.Get(), role: as(), n: tries.Get()}
		if t.role != "" {
			t.ref = "group/auto"
		}
		return t
	}, func(t try) {
		if t.n == 0 {
			return
		}
		res := nui.Load(d.p.Page, fmt.Sprintf("routing-try:%s:%s:%s:%d", t.ref, t.harness, t.role, t.n), func(ctx context.Context, src client.Source) (out *client.TryResult, err error) {
			err = groupsOf(src, func(api client.QuotaRoutingAPI) (err error) {
				out, err = api.TryRouteAs(ctx, t.ref, t.harness, t.role, "tools")
				return err
			})
			return out, err
		})
		nui.LoadedView(res, func() {
			ui.DynamicOn(res.Value, func(r *client.TryResult) {
				if r != nil {
					tryOut(r)
				}
			})
		})
	})
}

// tryOut is a dry run's answer, a line per candidate: the one picked,
// the ones skipped with why, the ones after it waiting.
func tryOut(r *client.TryResult) {
	k := nui.Tok()
	kit.Card().Style(s.Padding(10, 12), s.Gap(5)).Children(func() {
		for _, l := range tryHead(r) {
			say(nui.FSXs, k.Text2, l)
		}
		for i, x := range r.Slots {
			if i == 0 {
				ui.Text("✓ "+nui.T("{0} · {1}: {2}, picked", x.Model, x.Account, slotWhy(r, x))).Style(s.FontSize(nui.FSSm), s.FontWeight(600), s.TextColor(k.Text))
				continue
			}
			line := nui.T("{0} · {1}: after it, standby", x.Model, x.Account)
			if m := movedWhy(r, x); m != "" {
				line = nui.T("{0} · {1}: {2}, moved behind the others", x.Model, x.Account, m)
			}
			say(nui.FSSm, k.Text3, "· "+line)
		}
		for _, x := range r.Skipped {
			say(nui.FSSm, k.Text2, "✕ "+nui.T("{0} · {1}: {2}, skipped", x.Model, x.Account, skipWhy(x)))
		}
		if r.Nothing != "" {
			say(nui.FSSm, k.RedFG, nui.T(r.Nothing))
			if len(r.Paused) > 0 {
				say(nui.FSXs, k.RedFG, nui.T("Paused: {0}. A request now is refused; resume one on the Quotas page", strings.Join(r.Paused, ", ")))
			}
		}
		if len(r.Slots)+len(r.Skipped) == 0 && r.Nothing == "" {
			nui.Faint(nui.T("No candidates yet"))
		}
		if r.NoSticky {
			nui.Faint(nui.T("A conversation already on an account stays there; this try has none."))
		}
	})
}

// tryHead are the lines above a dry run's candidates: who it was asked
// as and the group's own rules, so the answer names what decided it.
func tryHead(r *client.TryResult) []string {
	var out []string
	if r.Defaulted != "" {
		for _, d := range defaultRoles() {
			if d[0] == r.Defaulted {
				out = append(out, nui.T("group/auto from {0} goes to group/{1}, its default", nui.T(d[1]), r.DefaultGroup))
			}
		}
	}
	if name := strategyName[r.Strategy]; name != "" && r.Strategy != "" {
		out = append(out, nui.T("Picked by: {0}", nui.T(name)))
	}
	if ru := r.Rules; ru != nil {
		if ru.Listed {
			out = append(out, nui.T("Only the accounts listed serve their models"))
		}
		switch {
		case ru.SwitchBelow > 0 && ru.SwitchAfter > 0:
			out = append(out, nui.T("Moves on under {0}% left or after {1} errors in a row", ru.SwitchBelow, ru.SwitchAfter))
		case ru.SwitchBelow > 0:
			out = append(out, nui.T("Moves on under {0}% left", ru.SwitchBelow))
		case ru.SwitchAfter > 0:
			out = append(out, nui.T("Moves on after {0} errors in a row", ru.SwitchAfter))
		}
	}
	return out
}

// slotWhy is why the first candidate was picked: what it has left, and
// its price when the group picks the cheapest.
func slotWhy(r *client.TryResult, x client.TrySlot) string {
	if r.Strategy == "cheap" && x.Price > 0 {
		return nui.T("{0}, ${1} per million tokens", slotLeft(x), fmt.Sprintf("%.2f", x.Price))
	}
	if m := movedWhy(r, x); m != "" {
		return nui.T("{0}; every other is worse off", m)
	}
	return slotLeft(x)
}

// movedWhy says which of the group's thresholds moved x, or "".
func movedWhy(r *client.TryResult, x client.TrySlot) string {
	switch x.Moved {
	case "low":
		below := 0
		if r.Rules != nil {
			below = r.Rules.SwitchBelow
		}
		return nui.T("{0}, under {1}%", slotLeft(x), below)
	case "errors":
		return nui.T("{0} errors in a row", x.Errors)
	}
	return ""
}

// slotLeft is what a candidate has left, in words.
func slotLeft(x client.TrySlot) string {
	if x.Used < 0 {
		return nui.T("no quota reading")
	}
	return nui.T("{0}% left", max(0, 100-int(x.Used+0.5)))
}

// skipWhy is why the router skipped a candidate (TrySlot.Skip).
func skipWhy(x client.TrySlot) string {
	switch x.Skip {
	case "paused":
		return nui.T("paused")
	case "spent":
		return nui.T("quota used up")
	case "resting":
		return nui.T("cooling down")
	case "no_model":
		return nui.T("This account may not use the model")
	case "not_listed":
		return nui.T("not one of the accounts this group lists")
	}
	return nui.T("not available now")
}
