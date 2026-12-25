package plan

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// runList is a rule's recent runs (the newest 10), each with the
// conversation it started; named says each run's rule. leave runs before
// one is opened.
func (p *page) runList(runs func() []client.AutoRuleRun, named bool, leave func()) {
	k := nui.Tok()
	small := s.Of(s.FontSize(nui.FSXs), s.SingleLine(true))
	ui.Column().Children(func() {
		ui.For(func() []client.AutoRuleRun { l := runs(); return l[:min(10, len(l))] }, func(r client.AutoRuleRun) string { return fmt.Sprint(r) }, func(r client.AutoRuleRun) {
			ui.Row().Style(s.Gap(10), s.Padding(5, 0), s.Align(s.Center)).Children(func() {
				nui.StatusDot(r.Status, 7)
				ui.Text(nui.RunTime(r.Started, true)).Style(small, s.TextColor(k.Text3), s.Width(96), s.NoShrink(true)).Tooltip(nui.FullTime(r.Started))
				sum := nui.T(r.Summary)
				if named {
					name := nui.T(cmp.Or(r.RuleName, runKind(r.Kind)))
					if sum != "" {
						name += " · " + sum
					}
					sum = name
				}
				ui.Text(cmp.Or(sum, statusText(r.Status))).Style(small, s.TextColor(k.Text2), s.Grow(1), s.MinWidth(0)).Tooltip(sum)
				ui.Show(func() bool { return r.Session != "" && hasAgent(p.Workspace(), r.Session) }, func() {
					nui.Btn(nui.T("Open conversation"), "", nui.BtnGhost, nui.BtnXs).OnClick(func() {
						leave()
						p.App.Go("/session/" + r.Session)
					})
				})
			})
		})
	})
}

// runsOf follows the runs keep wants, of those read.
func (p *page) runsOf(keep func([]client.AutoRuleRun) []client.AutoRuleRun) func() []client.AutoRuleRun {
	d := nui.Load(p.App, runsKey, loadRuns)
	return func() []client.AutoRuleRun {
		if v := d.Get(); v.Ready && v.Err == nil {
			return keep(v.Value)
		}
		return nil
	}
}

// otherRunsOf are the runs of no rule listed: a pipeline's, a deleted
// rule's.
func otherRunsOf(rules []client.AutoRule, runs []client.AutoRuleRun) []client.AutoRuleRun {
	var out []client.AutoRuleRun
	for _, r := range runs {
		if !slices.ContainsFunc(rules, func(x client.AutoRule) bool { return x.ID == r.Rule }) {
			out = append(out, r)
		}
	}
	return out
}

// runNow says what running r now will start, and starts it on a yes.
func (p *page) runNow(r client.AutoRule) {
	k := nui.Tok()
	p.OpenDialog(func(open *ui.Signal[bool]) {
		nui.Modal(open, nui.T("Run “{0}” now?", ruleLabel(r)), 460, func(func()) {
			ui.Text(nui.T("This starts the work now, as if its time or event had come:")).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2))
			ui.Text(Sentence(p.now(), r)+detail(r.What)).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text))
		}, func(done func()) {
			nui.Btn(nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).OnClick(done)
			nui.Btn(nui.T("Run"), "", nui.BtnPrimary, nui.BtnMd).Label(nui.T("Run") + ": " + ruleLabel(r)).OnClick(func() {
				done()
				p.do(func(ctx context.Context, x client.WorkspaceAPI) error { return x.RunAutoRule(ctx, r.ID) }, nil)
			})
		})
	})
}

func statusText(s client.Status) string {
	switch s {
	case client.StatusRunning:
		return nui.T("Running")
	case client.StatusWaiting:
		return nui.T("Waiting")
	case client.StatusError:
		return nui.T("Failed")
	case client.StatusStopped:
		return nui.T("Stopped")
	}
	return nui.T("Done")
}

func runKind(k string) string {
	if k == client.WorkflowPipeline {
		return "Pipeline"
	}
	return "Run"
}
