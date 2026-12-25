package plan

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// template is a plan to start from: the drawer opens with it filled in.
type template struct {
	label, desc string
	rule        *client.AutoRule
	event       *client.Deadline
}

// templates are the three of SPEC §5, in the page's language.
func templateList(w *client.Workspace, now time.Time) []template {
	morning := client.AutoRule{When: client.AutoWhen{Kind: client.WhenSchedule, Cron: "0 9 * * *"},
		What: client.AutoWhat{Do: client.DoTask, Text: nui.T("Sum up how every team is doing: what got done, what is stuck, what needs me.")}}
	if w != nil && w.Secretary != nil {
		morning.Name = nui.T("Morning summary")
	}
	quota := client.AutoRule{When: client.AutoWhen{Kind: client.WhenIdleQuota},
		What: client.AutoWhat{Do: client.DoTask, Text: nui.T("Quota that would go unused is about to reset. Take the next unfinished item from the project's plan or TODO and work on it.")}}
	fri := friday(now)
	ev := client.Deadline{Title: nui.T("Deliver by Friday"), StartPolicy: "before_deadline", DeadlineAt: fri, BufferMinutes: 24 * 60}
	if w != nil && len(w.Projects) > 0 {
		ev.ProjectID = w.Projects[0].ID
	}
	return []template{
		{nui.T("Every morning, a summary"), nui.T("Every day at 9:00, sum up how every team is doing"), &morning, nil},
		{nui.T("Go on when quota resets"), nui.T("When quota resets, start the queued work"), &quota, nil},
		{nui.T("Deliver by Friday"), nui.T("Due Friday 18:00, started a day ahead"), nil, &ev},
	}
}

// templates are the three cards; each opens the drawer filled in.
func (p *page) templates() {
	k := nui.Tok()
	ui.Show(p.full, func() {
		cards := ui.Row().Style(s.Gap(12), s.Wrap(true), s.Align(s.Stretch), s.Margin(8, 0, 0, 0))
		if p.Phone {
			cards = ui.Column().Style(s.Gap(10), s.Margin(8, 0, 0, 0))
		}
		cards.Children(func() {
			for i, t := range templateList(p.now(), time.Now()) {
				b := kit.CardButton().Label(t.label).Style(s.Gap(2))
				if !p.Phone {
					b.Style(s.Width(0), s.Grow(1), s.MinWidth(200))
				}
				b.Children(func() {
					ui.Text(t.label).Style(s.FontSize(nui.FS), s.FontWeight(600), s.TextColor(k.Text))
					ui.Text(t.desc).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2))
				}).OnClick(func() {
					w := p.now()
					p.openNew(planFrom(w, templateList(w, time.Now())[i]))
				})
			}
		})
	})
}

// empty is the page with no plan at all: what it is for, and the
// templates.
func (p *page) empty() {
	ui.Column().Style(s.Gap(nui.PageGap)).Children(func() {
		kit.Card().Style(s.Padding(18, 20)).Children(func() {
			kit.Empty(nui.T("Nothing planned yet"), func() {
				nui.Faint(nui.T("Start from a template, or tell the Secretary Bot: “finish the sign-in page by Friday”."))
			})
		})
		nui.SectLabel(nui.T("Templates"))
		p.templates()
	})
}
