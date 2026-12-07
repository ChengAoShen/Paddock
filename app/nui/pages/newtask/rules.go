package newtask

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/pages/workflows"
)

// The Rules step: a loop's stop condition and limits, a schedule's
// repeat, a trigger's event, a watch's target.

// numBox is a short number field ("—" when empty: no limit).
func numBox(c *ui.Context, v *string, width float32, label string) ui.Element {
	return nui.TextBox(c, v, "—").Width(width).Label(label)
}

// fieldDD is a dropdown of the rules (.nt-rules .dd): the field's material.
func fieldDD(c *ui.Context, v *string, opts []nui.Option) ui.Element {
	k := nui.Tok(c)
	return nui.Dropdown(c, v, opts, nui.DropdownOpts{}).Background(k.FieldBG).BorderColor(k.FieldBorder)
}

func translated(opts []nui.Option) []nui.Option {
	out := make([]nui.Option, len(opts))
	for i, o := range opts {
		o.Label = nui.T(o.Label)
		out[i] = o
	}
	return out
}

func rules(c *ui.Context, w *client.Workspace, f *form, kind string) {
	k := nui.Tok(c)
	small := func(s string) { ui.Text(c, s).FontSize(nui.FSSm).TextColor(k.Text) }
	if kind == kLoop {
		nui.FieldRow(c, nui.T("Stop when"), func() {
			fieldDD(c, &f.until, nui.Opts("tests", nui.T("Tests pass"), "command", nui.T("A command exits 0"), "judge", nui.T("A judge agent says done")))
		})
		if f.until != "judge" {
			nui.FieldRow(c, nui.T("Command"), func() {
				ph := "make check"
				if f.until == "tests" {
					ph = nui.T("the project's test command")
				}
				nui.TextBox(c, &f.command, ph).Font(nui.Mono).Grow(1).MinWidth(0)
			})
		}
	}
	if kind == kLoop || kind == kReview {
		nui.FieldRow(c, nui.T("Limits"), func() {
			ui.Row(c).Wrap().Gap(12).Children(func() {
				ui.Row(c).Gap(6).Children(func() {
					numBox(c, &f.maxRounds, 64, nui.T("rounds"))
					small(nui.T("rounds"))
				})
				if kind == kLoop {
					ui.Row(c).Gap(6).Children(func() {
						numBox(c, &f.maxMinutes, 72, nui.T("minutes"))
						small(nui.T("minutes"))
					})
					ui.Row(c).Gap(6).Children(func() {
						small("$")
						numBox(c, &f.maxCost, 72, "$")
					})
				}
			})
		})
	}
	if kind == kSchedule {
		nui.FieldRow(c, nui.T("Repeat"), func() {
			before := f.mode
			cron := f.cron()
			if nui.Seg(c, &f.mode, nui.Opts("daily", nui.T("Every day"), "weekdays", nui.T("Weekdays"), "hours", nui.T("Every N hours"), "raw", nui.T("Cron"))).Changed() {
				if f.mode == "raw" && before != "raw" {
					f.raw = cron
				}
			}
		})
		label := nui.T("At")
		switch f.mode {
		case "hours":
			label = nui.T("Every")
		case "raw":
			label = nui.T("Expression")
		}
		nui.FieldRow(c, label, func() {
			switch f.mode {
			case "daily", "weekdays":
				ui.TimeInput(c, &f.at).Label(nui.T("At")).Height(32).Padding(0, 10).Radius(nui.RBtn).
					Background(k.FieldBG).Border(1, k.FieldBorder).FontSize(nui.FS)
			case "hours":
				ui.Row(c).Gap(6).Children(func() {
					numBox(c, &f.hours, 64, nui.T("hours"))
					small(nui.T("hours"))
				})
			case "raw":
				nui.TextBox(c, &f.raw, "0 3 * * *").Font(nui.Mono).Width(200)
			}
			if f.mode != "raw" {
				ui.Text(c, f.cron()).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text3)
			}
		})
		nui.FieldRow(c, nui.T("Next runs"), func() {
			if e := f.cronErr(); e != "" {
				ui.Text(c, e).FontSize(nui.FSSm).TextColor(k.RedFG)
				return
			}
			ui.Row(c).Wrap().Gap(4).Children(func() {
				for i, t := range f.nextRuns(5) {
					nui.Chip(c.Key(i), "", nui.RunTime(t, true)).Tooltip(nui.FullTime(t))
				}
			})
		})
		nui.FieldRow(c, nui.T("Missed runs"), func() {
			nui.Seg(c, &f.missed, nui.Opts("skip", nui.T("Skip"), "once", nui.T("Catch up once"), "all", nui.T("Catch up all")))
		})
		nui.FieldRow(c, nui.T("Time zone"), func() {
			var opts []nui.Option
			for _, z := range zones() {
				opts = append(opts, nui.Option{Value: z, Label: strings.ReplaceAll(z, "_", " ")})
			}
			fieldDD(c, &f.tz, opts)
		})
	}
	if kind == kTrigger {
		nui.FieldRow(c, nui.T("When"), func() {
			fieldDD(c, &f.source, translated(workflows.TriggerSources))
		})
		if f.source != "webhook" {
			nui.FieldRow(c, nui.T("Filter"), func() {
				ph, tip := "main", nui.T("A branch")
				if f.source == "file_change" {
					ph, tip = "src/**/*.ts", nui.T("A glob of paths")
				}
				nui.TextBox(c, &f.filter, ph).Font(nui.Mono).Width(240).Tooltip(tip)
			})
		}
	}
	if kind == kSchedule || kind == kTrigger {
		nui.FieldRow(c, nui.T("Each run starts"), func() {
			t := f.team()
			if t == "" {
				t = kSolo
			}
			if fieldDD(c, &t, nui.Opts(kSolo, nui.T("Single agent"), kLeadWorkers, nui.T("Lead + workers"), kVariants, nui.T("Best of versions"))).Changed() {
				f.starts = t
				f.members = teamFor(w, t)
			}
		})
	}
	if kind == kWatch {
		nui.FieldRow(c, nui.T("Watch"), func() {
			nui.Seg(c, &f.target, translated(workflows.WatchTargets))
		})
		nui.FieldRow(c, nui.T("URL or id"), func() {
			ph := "deploy id or URL"
			switch f.target {
			case "pr":
				ph = "https://github.com/org/repo/pull/123"
			case "ci":
				ph = "https://github.com/org/repo/actions/runs/…"
			}
			nui.TextBox(c, &f.ref, ph).Font(nui.Mono).Grow(1).MinWidth(0)
		})
	}
}
