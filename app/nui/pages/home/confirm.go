package home

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

const (
	proposalEvent = "event"
	proposalRule  = "rule"
)

type botProposal struct {
	kind      string // proposalEvent | proposalRule
	raw       string
	title     string
	task      string
	projectID string
	deadline  time.Time
	cron      string
	whenLabel string
	busy      bool
	err       error
}

type proposalPatterns struct {
	iso        *regexp.Regexp
	hm         *regexp.Regexp
	ap         *regexp.Regexp
	cnh        *regexp.Regexp
	ruleCN     *regexp.Regexp
	ruleEN     *regexp.Regexp
	eventCNDay *regexp.Regexp
	eventENDay *regexp.Regexp
}

func compileProposalPatterns() proposalPatterns {
	return proposalPatterns{
		iso:        regexp.MustCompile(`(\d{4})-(\d{1,2})-(\d{1,2})`),
		hm:         regexp.MustCompile(`(?i)\b(?:at\s+)?(\d{1,2}):(\d{2})(?:\s*(am|pm))?\b`),
		ap:         regexp.MustCompile(`(?i)\b(?:at\s+)?(\d{1,2})\s*(am|pm)\b`),
		cnh:        regexp.MustCompile(`(\d{1,2})\s*[点點](?:(\d{1,2})\s*分?|半)?`),
		ruleCN:     regexp.MustCompile(`^(?:请|帮我)?\s*(每天|每日|每个工作日|工作日|每(?:周|星期)([一二三四五六日天]))`),
		ruleEN:     regexp.MustCompile(`(?i)^(?:please\s+)?(?:(every\s+day|daily)|(every\s+weekday|weekdays)|every\s+(monday|tuesday|wednesday|thursday|friday|saturday|sunday|mon|tue|wed|thu|fri|sat|sun))\b`),
		eventCNDay: regexp.MustCompile(`^(?:请|帮我)?\s*(今天|明天|后天|(?:(这周|本周|下周))?(?:周|星期)([一二三四五六日天]))`),
		eventENDay: regexp.MustCompile(`(?i)^(?:please\s+)?(?:by\s+|on\s+)?(today|tomorrow|(?:(this|next)\s+)?(monday|tuesday|wednesday|thursday|friday|saturday|sunday|mon|tue|wed|thu|fri|sat|sun))\b`),
	}
}

func parseBotProposal(text string, now time.Time) *botProposal {
	raw := strings.TrimSpace(text)
	if raw == "" {
		return nil
	}
	rx := compileProposalPatterns()
	if p := parseRuleProposal(rx, raw); p != nil {
		return p
	}
	return parseEventProposal(rx, raw, now)
}

func parseRuleProposal(rx proposalPatterns, raw string) *botProposal {
	var dow, rest, label string
	if m := rx.ruleCN.FindStringSubmatchIndex(raw); m != nil {
		token := raw[m[2]:m[3]]
		rest = raw[m[1]:]
		switch {
		case token == "每天" || token == "每日":
			dow = "*"
			label = nui.T("Every day")
		case token == "每个工作日" || token == "工作日":
			dow = "1-5"
			label = nui.T("Weekdays")
		case m[4] >= 0:
			wd := cnWeekday(raw[m[4]:m[5]])
			dow = strconv.Itoa(int(wd))
			label = weekdayLabel(wd)
		}
	} else if m := rx.ruleEN.FindStringSubmatchIndex(raw); m != nil {
		rest = raw[m[1]:]
		switch {
		case m[2] >= 0:
			dow = "*"
			label = nui.T("Every day")
		case m[4] >= 0:
			dow = "1-5"
			label = nui.T("Weekdays")
		case m[6] >= 0:
			wd := enWeekday(raw[m[6]:m[7]])
			dow = strconv.Itoa(int(wd))
			label = weekdayLabel(wd)
		}
	} else {
		return nil
	}

	hour, min, hasTime, rest := extractClock(rx, rest)
	if !hasTime {
		hour, min = 9, 0
	}
	task := cleanProposalTitle(rest)
	if task == "" {
		return nil
	}
	cron := fmt.Sprintf("%d %d * * %s", min, hour, dow)
	return &botProposal{
		kind:      proposalRule,
		raw:       raw,
		title:     trimRunes(task, 60),
		task:      task,
		cron:      cron,
		whenLabel: fmt.Sprintf("%s %02d:%02d (%s)", label, hour, min, cron),
	}
}

func parseEventProposal(rx proposalPatterns, raw string, now time.Time) *botProposal {
	loc := now.Location()
	var day time.Time
	var rest string

	if m := rx.iso.FindStringSubmatchIndex(raw); m != nil && m[0] <= 12 {
		y, _ := strconv.Atoi(raw[m[2]:m[3]])
		mo, _ := strconv.Atoi(raw[m[4]:m[5]])
		d, _ := strconv.Atoi(raw[m[6]:m[7]])
		if mo < 1 || mo > 12 || d < 1 || d > 31 {
			return nil
		}
		day = time.Date(y, time.Month(mo), d, 0, 0, 0, 0, loc)
		rest = strings.TrimSpace(raw[:m[0]] + " " + raw[m[1]:])
	} else if m := rx.eventCNDay.FindStringSubmatchIndex(raw); m != nil {
		token := raw[m[2]:m[3]]
		rest = raw[m[1]:]
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
		switch token {
		case "今天":
			day = today
		case "明天":
			day = today.AddDate(0, 0, 1)
		case "后天":
			day = today.AddDate(0, 0, 2)
		default:
			if m[6] < 0 {
				return nil
			}
			wd := cnWeekday(raw[m[6]:m[7]])
			nextWeek := m[4] >= 0 && raw[m[4]:m[5]] == "下周"
			day = nextWeekdayDate(today, wd, nextWeek)
		}
	} else if m := rx.eventENDay.FindStringSubmatchIndex(raw); m != nil {
		token := strings.ToLower(raw[m[2]:m[3]])
		rest = raw[m[1]:]
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
		switch token {
		case "today":
			day = today
		case "tomorrow":
			day = today.AddDate(0, 0, 1)
		default:
			if m[6] < 0 {
				return nil
			}
			wd := enWeekday(raw[m[6]:m[7]])
			nextWeek := m[4] >= 0 && strings.EqualFold(raw[m[4]:m[5]], "next")
			day = nextWeekdayDate(today, wd, nextWeek)
		}
	} else {
		return nil
	}

	hour, min, hasTime, rest := extractClock(rx, rest)
	if !hasTime {
		hour, min = 18, 0
	}
	deadline := time.Date(day.Year(), day.Month(), day.Day(), hour, min, 0, 0, loc)
	// If someone writes "周三 14:00" on Wednesday at 16:00 without a date, move to next week.
	if !rx.iso.MatchString(raw) && !strings.HasPrefix(raw, "今天") && !strings.HasPrefix(strings.ToLower(raw), "today") && !deadline.After(now) {
		deadline = deadline.AddDate(0, 0, 7)
	}
	title := cleanProposalTitle(rest)
	if title == "" {
		return nil
	}
	return &botProposal{
		kind:      proposalEvent,
		raw:       raw,
		title:     trimRunes(title, 60),
		task:      title,
		deadline:  deadline,
		whenLabel: deadline.Format("2006-01-02 15:04") + " · " + weekdayLabel(deadline.Weekday()),
	}
}

func extractClock(rx proposalPatterns, s string) (hour, min int, ok bool, rest string) {
	trimmed := strings.TrimLeft(s, " \t,，:：")
	if m := rx.hm.FindStringSubmatchIndex(trimmed); m != nil && m[0] <= 8 {
		h, _ := strconv.Atoi(trimmed[m[2]:m[3]])
		mi, _ := strconv.Atoi(trimmed[m[4]:m[5]])
		if m[6] >= 0 {
			h = applyAMPM(h, trimmed[m[6]:m[7]])
		}
		if h >= 0 && h <= 23 && mi >= 0 && mi <= 59 {
			return h, mi, true, strings.TrimSpace(trimmed[:m[0]] + " " + trimmed[m[1]:])
		}
	}
	if m := rx.ap.FindStringSubmatchIndex(trimmed); m != nil && m[0] <= 8 {
		h, _ := strconv.Atoi(trimmed[m[2]:m[3]])
		h = applyAMPM(h, trimmed[m[4]:m[5]])
		if h >= 0 && h <= 23 {
			return h, 0, true, strings.TrimSpace(trimmed[:m[0]] + " " + trimmed[m[1]:])
		}
	}
	if m := rx.cnh.FindStringSubmatchIndex(trimmed); m != nil && m[0] <= 8 {
		h, _ := strconv.Atoi(trimmed[m[2]:m[3]])
		mi := 0
		if m[4] >= 0 {
			mi, _ = strconv.Atoi(trimmed[m[4]:m[5]])
		} else if strings.HasSuffix(trimmed[m[0]:m[1]], "半") {
			mi = 30
		}
		if h >= 0 && h <= 23 && mi >= 0 && mi <= 59 {
			return h, mi, true, strings.TrimSpace(trimmed[:m[0]] + " " + trimmed[m[1]:])
		}
	}
	return 0, 0, false, s
}

func applyAMPM(h int, mer string) int {
	switch strings.ToLower(mer) {
	case "pm":
		if h < 12 {
			return h + 12
		}
	case "am":
		if h == 12 {
			return 0
		}
	}
	return h
}

func cleanProposalTitle(s string) string {
	s = strings.TrimSpace(s)
	for {
		before := s
		for _, prefix := range []string{"之前", "前", "提醒我", "帮我", "安排", "创建", "at ", "by ", "to ", "remind me to ", ":", "：", ",", "，", "—", "-"} {
			if strings.HasPrefix(strings.ToLower(s), prefix) {
				s = strings.TrimSpace(s[len(prefix):])
			}
		}
		if s == before {
			break
		}
	}
	return s
}

func cnWeekday(s string) time.Weekday {
	switch s {
	case "一":
		return time.Monday
	case "二":
		return time.Tuesday
	case "三":
		return time.Wednesday
	case "四":
		return time.Thursday
	case "五":
		return time.Friday
	case "六":
		return time.Saturday
	default:
		return time.Sunday
	}
}

func enWeekday(s string) time.Weekday {
	switch strings.ToLower(s) {
	case "mon", "monday":
		return time.Monday
	case "tue", "tuesday":
		return time.Tuesday
	case "wed", "wednesday":
		return time.Wednesday
	case "thu", "thursday":
		return time.Thursday
	case "fri", "friday":
		return time.Friday
	case "sat", "saturday":
		return time.Saturday
	default:
		return time.Sunday
	}
}

func weekdayLabel(wd time.Weekday) string {
	switch wd {
	case time.Monday:
		return nui.T("Mon")
	case time.Tuesday:
		return nui.T("Tue")
	case time.Wednesday:
		return nui.T("Wed")
	case time.Thursday:
		return nui.T("Thu")
	case time.Friday:
		return nui.T("Fri")
	case time.Saturday:
		return nui.T("Sat")
	default:
		return nui.T("Sun")
	}
}

func nextWeekdayDate(today time.Time, target time.Weekday, forceNextWeek bool) time.Time {
	delta := (int(target) - int(today.Weekday()) + 7) % 7
	if forceNextWeek {
		// Next calendar week (Monday-based offset).
		curMonOffset := (int(today.Weekday()) + 6) % 7
		targetMonOffset := (int(target) + 6) % 7
		daysToNextMon := 7 - curMonOffset
		return today.AddDate(0, 0, daysToNextMon+targetMonOffset)
	}
	return today.AddDate(0, 0, delta)
}

func trimRunes(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen]) + "…"
}

func defaultProposalProject(w *client.Workspace, raw string, requireProject bool) string {
	lower := strings.ToLower(raw)
	first := ""
	for _, proj := range w.Projects {
		if proj.NoNewWork() {
			continue
		}
		if first == "" {
			first = proj.ID
		}
		if proj.Name != "" && strings.Contains(lower, strings.ToLower(proj.Name)) {
			return proj.ID
		}
	}
	if requireProject {
		return first
	}
	return ""
}

func proposalCard(c *ui.Context, p *nui.Page, w *client.Workspace, st *state, session, route string) {
	prop := st.proposal
	if prop == nil {
		return
	}
	if c.Shortcut(0, ui.KeyEscape) && !prop.busy {
		st.proposal = nil
		return
	}
	k := nui.Tok(c)
	nui.Card(c.Key("bot-proposal")).Padding(10, 12).Gap(8).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if prop.kind == proposalRule {
				nui.Pill(c, nui.T("Automatic rule"), nui.ToneAccent)
			} else {
				nui.Pill(c, nui.T("Scheduled event"), nui.ToneAccent)
			}
			ui.Text(c, nui.T("Confirm before creating")).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).Grow(1).Shrink(1)
			if nui.IconBtn(c, "xmark", nui.T("Cancel"), 12).Disabled(prop.busy).Clicked() {
				st.proposal = nil
			}
		})
		nui.FieldRow(c, nui.T("Title"), func() {
			nui.TextBox(c.Key("title"), &prop.title, nui.T("Title")).Disabled(prop.busy)
		})
		nui.FieldRow(c, nui.T("When"), func() {
			ui.Text(c, prop.whenLabel).FontSize(nui.FSSm).TextColor(k.Text2).Wrap()
		})
		if len(w.Projects) > 0 {
			options := nui.Opts("", nui.T("No project"))
			for _, proj := range w.Projects {
				if !proj.NoNewWork() || proj.ID == prop.projectID {
					options = append(options, nui.Option{Value: proj.ID, Label: cmp.Or(proj.Name, proj.ID)})
				}
			}
			nui.FieldRow(c, nui.T("Project"), func() {
				nui.Dropdown(c.Key("project"), &prop.projectID, options, nui.DropdownOpts{}).Disabled(prop.busy)
			})
		}
		if prop.err != nil {
			nui.ErrorText(c, nui.ErrText(prop.err))
		}
		ui.Row(c).Wrap().Gap(8).Children(func() {
			if nui.Btn(c, nui.T("Confirm & create"), "check", nui.BtnPrimary, nui.BtnSm).Disabled(prop.busy || strings.TrimSpace(prop.title) == "").Clicked() {
				confirmProposal(p, w, st, session)
			}
			if session != "" && nui.Btn(c, nui.T("Send to Bot instead"), "", nui.BtnDefault, nui.BtnSm).Disabled(prop.busy).Clicked() {
				raw := prop.raw
				st.proposal = nil
				sendToBot(p, st, session, raw)
			}
			if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnSm).Disabled(prop.busy).Clicked() {
				st.proposal = nil
			}
		})
	})
}

func confirmProposal(p *nui.Page, w *client.Workspace, st *state, session string) {
	prop := st.proposal
	if prop == nil || prop.busy {
		return
	}
	title := strings.TrimSpace(prop.title)
	if title == "" {
		return
	}
	prop.busy = true
	prop.err = nil
	projectDir := ""
	for _, proj := range w.Projects {
		if proj.ID == prop.projectID {
			projectDir = proj.Path
			break
		}
	}
	// The card is a proposal in the Hub's one queue, the person's own
	// (client.ProposedByPersonQuick): their click is its yes, and the Hub
	// writes it (it stays in the queue, saying why, if that fails).
	p.App.DoErr(func(ctx context.Context, src client.Source) error {
		api, ok := src.(client.Proposer)
		if !ok {
			return client.ErrUnsupported
		}
		if prop.kind == proposalRule {
			where := client.AutoWhere{Shape: "single", Dir: projectDir, Permission: "ask"}
			if projectDir == "" && session != "" {
				where = client.AutoWhere{Place: session}
			}
			_, err := api.ProposeAutoRule(ctx, client.AutoRule{
				Name:  title,
				When:  client.AutoWhen{Kind: client.WhenSchedule, Cron: prop.cron},
				Where: where,
				What:  client.AutoWhat{Do: client.DoTask, Text: cmp.Or(prop.task, title)},
			}, true)
			return err
		}
		_, err := api.ProposeEvent(ctx, client.Deadline{
			ProjectID:     prop.projectID,
			Title:         title,
			Description:   prop.raw,
			DeadlineAt:    prop.deadline.UTC(),
			StartPolicy:   "when_quota",
			BufferMinutes: 60,
		}, true)
		return err
	}, func(err error) {
		prop.busy = false
		if err != nil {
			prop.err = err
			return
		}
		kind := prop.kind
		st.proposal = nil
		if strings.TrimSpace(st.comp.Text) == prop.raw {
			st.comp.Text = ""
		}
		if kind == proposalRule {
			p.App.Toast(nui.T("Automatic rule created"))
		} else {
			p.App.Toast(nui.T("Event created"))
		}
	})
}
