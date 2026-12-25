package session

import (
	"context"
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// reviewCard is a review the agent ran itself (Codex's /review): what it
// reviewed, its verdict and its findings; a finding opens its file's diff in
// the Changes panel.
func (cv *convo) reviewCard(it *client.Item) {
	k, r := nui.Tok(), it.Review
	head := nui.T("Review")
	if r.Target != "" {
		head = nui.T("Review of {0}", r.Target)
	}
	nui.Card().Style(s.Padding(12, 14), s.Gap(10)).Label(nui.T("Review")).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			nui.Icon("magnifyingglass", 13).Style(s.TextColor(k.AccentInk))
			ui.Text(head).Style(s.FontSize(nui.FSSm), s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true), s.Shrink(1))
			ui.Spacer()
			switch {
			case r.Running:
				reviewing()
			case len(r.Findings) == 0:
				ui.Text(nui.T("No findings")).Style(s.FontSize(nui.FSXs), s.TextColor(k.GreenFG))
			default:
				ui.Text(nui.T("{0} findings", len(r.Findings))).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text3))
			}
		})
		if r.Text != "" {
			ui.Text(r.Text).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2))
		}
		for _, f := range r.Findings {
			cv.finding(f)
		}
	})
}

func reviewing() {
	ui.Spinner().Style(s.Width(12), s.Height(12))
	ui.Text(nui.T("Reviewing…")).Style(s.FontSize(nui.FSXs), s.TextColor(nui.Tok().Text3), s.NoShrink(true))
}

// finding is one finding: its priority, title and place; a click opens the
// file's diff.
func (cv *convo) finding(f client.ReviewFinding) {
	k := nui.Tok()
	file := relPath(ui.Untrack(cv.dir), []string{f.File})
	where := file
	switch {
	case f.Start > 0 && f.End > f.Start:
		where += fmt.Sprintf(":%d–%d", f.Start, f.End)
	case f.Start > 0:
		where += fmt.Sprintf(":%d", f.Start)
	}
	ui.ButtonBase().Style(s.Padding(8, 10), s.Gap(4), s.Radius(8), s.Justify(s.Start), s.Align(s.Stretch), s.Direction(s.Vertical), s.BorderWidth(1), s.BorderColor(k.Hairline), s.Hover(s.Background(k.Hover))).
		Label(f.Title).Tooltip(nui.T("Open {0}'s diff", file)).OnClick(func() {
		if f.File != "" {
			cv.openInChanges(file)
		}
	}).Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			if f.Priority != "" {
				col, bg := k.Text2, k.Well
				switch f.Priority {
				case "P0", "P1":
					col, bg = k.RedFG, k.RedBG
				case "P2":
					col, bg = k.OrangeFG, k.OrangeBG
				}
				kit.Fill(ui.Text(f.Priority).Style(s.FontSize(nui.FS2xs), s.FontWeight(600), s.TextColor(col), s.Padding(1, 5)), bg, 4).Style(s.NoShrink(true))
			}
			ui.Text(f.Title).Style(s.FontSize(nui.FSSm), s.FontWeight(500), s.TextColor(k.Text), s.Shrink(1))
		})
		if where != "" {
			ui.Text(where).Style(s.Font(nui.Mono), s.FontSize(nui.FSXs), s.TextColor(k.AccentInk), s.SingleLine(true)).TruncateStart()
		}
		if f.Body != "" {
			ui.Text(f.Body).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text2))
		}
	})
}

// ── the card ─────────────────────────────────────────────────

// reviewerName is the name a review card gives its reviewer: a team's own
// role names ("lead", "Reviewer") in the page's language.
func reviewerName(by string) string {
	switch strings.ToLower(by) {
	case "lead":
		return nui.T("Lead")
	case "reviewer":
		return nui.T("Reviewer")
	}
	return by
}

// targetText is what a review looked at, as the Hub says it
// (internal/team review.go reviewDiff), in the person's words.
func targetText(s string) string {
	switch {
	case s == "the uncommitted changes":
		return nui.T("Uncommitted changes")
	case s == "its done report":
		return nui.T("Its done report")
	case strings.HasPrefix(s, "the changes against "):
		return nui.T("Against {0}", strings.TrimPrefix(s, "the changes against "))
	case strings.HasPrefix(s, "commit "):
		return nui.T("Commit {0}", strings.TrimPrefix(s, "commit "))
	}
	return s
}

// programLogo is a program's icon key.
func programLogo(w *client.Workspace, id string) string {
	if w != nil {
		for _, pr := range w.Programs {
			if pr.ID == id {
				return pr.Icon
			}
		}
	}
	return client.IconFor(id)
}

// agentReviewCard is another agent's review: who reviewed, what, its
// findings as it wrote them, and Send back.
func (cv *convo) agentReviewCard(it *client.Item) {
	k, r := nui.Tok(), it.Review
	head := nui.T("Review by {0}", reviewerName(r.By))
	said := func(text string, fg, bg s.Color) {
		kit.Fill(ui.Text(text).Style(s.FontSize(nui.FSXs), s.FontWeight(600), s.TextColor(fg), s.Padding(1, 6)), bg, 4).Style(s.NoShrink(true))
	}
	nui.Card().Style(s.Padding(12, 14), s.Gap(10)).Label(head).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			if r.Program != "" {
				nui.Logo(programLogo(ui.Untrack(cv.w), r.Program), r.By, 16)
			} else {
				nui.Icon("magnifyingglass", 13).Style(s.TextColor(k.AccentInk))
			}
			ui.Text(head).Style(s.FontSize(nui.FSSm), s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true), s.Shrink(1))
			if r.Model != "" {
				ui.Text(client.ModelLabel(nil, r.Model)).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.SingleLine(true), s.Shrink(2))
			}
			ui.Spacer()
			switch {
			case r.Running:
				reviewing()
			case r.Error != "":
				ui.Text(nui.T("Did not finish")).Style(s.FontSize(nui.FSXs), s.TextColor(k.RedFG), s.NoShrink(true))
			case r.Verdict == "approve":
				said(nui.T("Approved"), k.GreenFG, k.GreenBG)
			case r.Verdict == "revise":
				said(nui.T("Changes asked"), k.OrangeFG, k.OrangeBG)
			}
		})
		what := targetText(r.Target)
		if r.Auto && r.Rounds > 0 {
			what = nui.T("Round {0} of {1}", r.Round, r.Rounds)
		}
		if what != "" {
			nui.Faint(what)
		}
		switch {
		case r.Error != "":
			// The reviewer's turn failed (an upstream error, out of
			// allowance): no findings, and Retry asks it again.
			plain, _ := nui.PlainError(r.Error)
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(nui.T("The review did not finish: {0}", plain)).Style(s.FontSize(nui.FSSm), s.TextColor(k.RedFG), s.Grow(1), s.Shrink(1), s.MinWidth(0))
				nui.Btn(nui.T("Retry"), "arrow.triangle.2.circlepath", nui.BtnDefault, nui.BtnSm).Style(s.NoShrink(true)).Tooltip(nui.T("Ask the same reviewer again")).OnClick(func() {
					cv.team(func(ctx context.Context, t client.TeamAPI) error { return t.RetryReview(ctx, cv.id, r.ID) })
				})
			})
		case r.Text != "":
			markdown.View(r.Text, cv.st.md)
		}
		if r.Running || r.Error != "" {
			return
		}
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			switch {
			case r.Auto && r.Sent:
				nui.Faint(nui.T("Its findings went back to the agent by themselves."))
			case r.Sent:
				nui.Icon("checkmark", 12).Style(s.TextColor(k.GreenFG))
				nui.Faint(nui.T("Sent back"))
			case r.Auto || r.Verdict == "approve" && r.Text == "":
			default:
				ui.Spacer()
				nui.Btn(nui.T("Send back"), "arrow.uturn.backward", nui.BtnDefault, nui.BtnSm).Tooltip(nui.T("Give the findings to this agent as its next message")).OnClick(func() {
					cv.team(func(ctx context.Context, t client.TeamAPI) error { return t.SendBackReview(ctx, cv.id, r.ID) })
				})
			}
		})
	})
}

// team is doing something with the source's team operations.
func (cv *convo) team(fn func(ctx context.Context, t client.TeamAPI) error) {
	cv.do(func(ctx context.Context, src client.Source) error {
		t, err := teamOps(src)
		if err != nil {
			return err
		}
		return fn(ctx, t)
	})
}
