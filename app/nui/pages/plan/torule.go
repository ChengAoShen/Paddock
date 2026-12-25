package plan

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
	"time"

	"paddock/app/client"
	"paddock/app/nui"
)

// ── The schedule ────────────────────────────────────────────

// readCron sets the builder from an expression it can show.
func (e *editor) readCron(expr string) {
	if expr == "" {
		return
	}
	e.mode, e.raw = "raw", expr
	f := strings.Fields(expr)
	if len(f) != 5 || f[2] != "*" || f[3] != "*" {
		return
	}
	m, err1 := strconv.Atoi(f[0])
	h, err2 := strconv.Atoi(f[1])
	switch {
	case err1 == nil && err2 == nil && f[4] == "*":
		e.mode = "daily"
	case err1 == nil && err2 == nil && f[4] == "1-5":
		e.mode = "weekdays"
	case err1 == nil && err2 == nil && len(f[4]) == 1 && f[4] >= "0" && f[4] <= "6":
		e.mode, e.day = "weekly", f[4]
	case f[0] == "0" && strings.HasPrefix(f[1], "*/") && f[4] == "*":
		e.mode, e.hours = "hours", strings.TrimPrefix(f[1], "*/")
		return
	default:
		return
	}
	now := time.Now()
	e.at = time.Date(now.Year(), now.Month(), now.Day(), h, m, 0, 0, time.Local)
}

// cron is the builder's expression.
func (e editor) cron() string {
	h, m := e.at.Hour(), e.at.Minute()
	switch e.mode {
	case "daily":
		return fmt.Sprintf("%d %d * * *", m, h)
	case "weekdays":
		return fmt.Sprintf("%d %d * * 1-5", m, h)
	case "weekly":
		return fmt.Sprintf("%d %d * * %s", m, h, cmp.Or(e.day, "1"))
	case "hours":
		n, _ := strconv.Atoi(strings.TrimSpace(e.hours))
		return fmt.Sprintf("0 */%d * * *", min(23, max(1, n)))
	}
	return strings.TrimSpace(e.raw)
}

func cronErr(expr string) string {
	if strings.HasPrefix(expr, "@") {
		return ""
	}
	if len(strings.Fields(expr)) != 5 {
		return nui.T("A cron expression has 5 fields: minute hour day month weekday.")
	}
	if _, err := client.ParseCron(expr); err != nil {
		return err.Error()
	}
	return ""
}

// cronText says a schedule in words where it can: "every day at 03:00".
func cronText(expr string) string { return nui.CronWords(expr) }

// ── From the form to the rule ───────────────────────────────

// rule is the form's rule (whole, even when something is missing, for the
// sentence at the foot) and the first thing missing, if any.
func (e editor) rule() (client.AutoRule, problem) {
	r := e.r
	var p problem
	fail := func(at, msg string) {
		if p.msg == "" {
			p = problem{at, msg}
		}
	}
	// The rule's WHEN as read, kept whole while its kind stays (what the
	// editor does not show: a time zone, intervals, overlap…).
	orig := e.r.When
	base := func(kind string) client.AutoWhen {
		if orig.Kind == kind {
			return orig
		}
		return client.AutoWhen{Kind: kind, Overlap: orig.Overlap, Cooldown: orig.Cooldown}
	}
	watch := func(source string) client.AutoWhen {
		w := base(client.WhenWatch)
		if w.Source != source {
			w = client.AutoWhen{Kind: client.WhenWatch, Overlap: orig.Overlap, Cooldown: orig.Cooldown}
		}
		w.Source = source
		return w
	}
	var w client.AutoWhen
	switch e.event {
	case "schedule":
		w = base(client.WhenSchedule)
		w.Cron, w.TZ = e.cron(), client.ZoneOr(nil, cmp.Or(e.zone, w.TZ))
		if msg := cronErr(w.Cron); msg != "" {
			fail("when", msg)
		}
	case "deadline":
		w = base(client.WhenDeadline)
		w.EventID = e.eventID
		t, err := time.ParseInLocation(whenDT, strings.TrimSpace(e.deadline), nui.ZoneLoc(e.zone))
		if err != nil {
			fail("when", nui.T("Give the deadline as a date and time: {0}.", "2026-12-20 18:00"))
		}
		w.Deadline = t
		if n, err := strconv.Atoi(strings.TrimSpace(e.buffer)); err == nil && n > 0 {
			w.BufferMinutes = n
		}
	case "git":
		w = base(client.WhenGit)
		w.Branch = strings.TrimSpace(e.branch)
	case "pr_opened":
		if e.follow {
			w = watch("pr")
			w.Repo, w.PR = readPR(e.pr)
			if w.PR == 0 {
				fail("when", nui.T("Give the pull request: its URL or number."))
			}
		} else {
			w = base(client.WhenGitHub)
			w.Events = []string{"pr_opened"}
		}
	case "ci_failed":
		if e.follow {
			w = watch("ci")
			w.Ref = strings.TrimSpace(e.branch)
			if w.Ref == "" {
				fail("when", nui.T("Give the branch whose CI to follow."))
			}
		} else {
			w = base(client.WhenGitHub)
			w.Events, w.Branch = []string{"ci_failed"}, strings.TrimSpace(e.branch)
		}
	case "files":
		w = base(client.WhenFiles)
		w.Patterns = strings.Fields(e.patterns)
	case "webhook":
		w = base(client.WhenWebhook)
	case "watch_deploy":
		w = watch("deploy")
		w.Command = strings.TrimSpace(e.command)
		if w.Command == "" {
			fail("when", nui.T("Give the command that checks the deploy."))
		}
	case "done":
		w = base(client.WhenDone)
		w.Place = orig.Place
		if w.Place == "" {
			fail("when", nui.T("Choose the agent whose finished work starts the rule."))
		}
	case "idle_quota":
		w = base(client.WhenIdleQuota)
		w.Provider = strings.TrimSpace(e.provider)
	default:
		w = orig // a kind the editor does not know: as it was
	}
	r.When = w
	if e.who.to == toExisting {
		r.Where = client.AutoWhere{Place: r.Where.Place}
		if r.Where.Place == "" {
			fail("where", nui.T("Choose the agent the work goes to."))
		}
		r.What.Review = nil
		if r.What.Do == client.DoReview {
			r.What.Review = e.review()
			if r.What.Review.What == client.ReviewCommit && r.What.Review.Commit == "" {
				fail("what", nui.T("Which commit?"))
			}
		}
		if w.Kind == client.WhenDone && w.Place != "" && w.Place == r.Where.Place && !(r.What.Review != nil && !r.What.Review.By.Self) {
			fail("where", nui.T("An agent's finished work cannot go back to itself."))
		}
	} else {
		r.Where.Place = ""
		if strings.TrimSpace(r.Where.Dir) == "" {
			fail("where", nui.T("Choose a folder."))
		}
		if len(r.Where.Members) == 0 || r.Where.Members[0].Program != e.lead {
			r.Where.Members = []client.Member{{Role: client.RoleLead, Program: e.lead}}
		}
		r.Where.Members = append([]client.Member(nil), r.Where.Members...)
		r.Where.Members[0].Mode = e.perm
		if r.What.Do == client.DoHandoff || r.What.Do == client.DoReview {
			fail("what", nui.T("Handing over and reviewing go to an agent that is there."))
		}
	}
	if strings.TrimSpace(r.What.Text) == "" && (r.What.Do == client.DoTask || r.What.Do == client.DoGoal) {
		fail("what", nui.T("Say what to do: the task or the goal."))
	}
	return r, p
}

// readPR reads "https://github.com/o/r/pull/12", "o/r#12" or "12".
func readPR(s string) (repo string, n int) {
	s = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(s), "https://"), "github.com/"), "/")
	if i := strings.Index(s, "/pull/"); i >= 0 {
		repo, s = s[:i], s[i+6:]
	} else if i := strings.LastIndex(s, "#"); i >= 0 {
		repo, s = s[:i], s[i+1:]
	}
	n, _ = strconv.Atoi(s)
	return repo, n
}
