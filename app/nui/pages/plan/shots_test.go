package plan

import (
	"os"
	"testing"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// The page's states in Chinese, on a computer and a phone; pictures with
// NUI_SHOTS=<dir>.
func TestPlanShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	review := client.AutoRule{When: client.AutoWhen{Kind: client.WhenGitHub, Events: []string{"pr_opened"}}, Where: client.AutoWhere{Place: "a-backend"},
		What: client.AutoWhat{Do: client.DoReview, Text: "先看接口改动。",
			Review: &client.ReviewInput{What: client.ReviewBranch, Base: "main", By: client.ReviewBy{Program: "codex", Model: "gpt-6.2-sol"}}}}
	for _, x := range []struct {
		name, path string
		w, h       float32
		empty      bool
		edit       *client.AutoRule
		click      []string
	}{
		{name: "plan", path: "/plan", w: 1440, h: 1300},
		{name: "plan-phone", path: "/plan", w: 402, h: 1500},
		{name: "rules", path: "/plan?tab=rules", w: 1440, h: 1000},
		{name: "rules-1000", path: "/plan?tab=rules", w: 1000, h: 1000},
		{name: "rules-phone", path: "/plan?tab=rules", w: 402, h: 1500},
		{name: "empty", path: "/plan", w: 1440, h: 900, empty: true},
		{name: "empty-phone", path: "/plan", w: 402, h: 874, empty: true},
		{name: "new", path: "/plan?new=1", w: 1440, h: 1000},
		{name: "new-phone", path: "/plan?new=1", w: 402, h: 1100},
		{name: "new-target", path: "/plan?new=1&target=a-backend", w: 1440, h: 1000},
		{name: "new-deadline", path: "/plan?new=1", w: 1440, h: 1100, click: []string{"One deadline"}},
		{name: "edit", path: "/plan?tab=rules", w: 1440, h: 1100, edit: &client.AutoRule{ID: "ru-ci"}},
		{name: "review", path: "/plan?tab=rules", w: 1440, h: 1100, edit: &review},
	} {
		t.Run(x.name, func(t *testing.T) {
			m := sample.New(false)
			if x.empty {
				clear(t, m, true)
			}
			phone := x.w == 402
			a, _ := nuitest.App(t, m, "zh", x.path, nui.Platform{Sample: true, Phone: phone, ShellVersion: "test"})
			if x.edit != nil {
				r := *x.edit
				if r.ID != "" {
					r = rule(t, m, r.ID)
				}
				nui.EditRule(a, r)
			}
			view := a.View
			if phone {
				view = a.PhoneView(x.path)
			}
			tt := nuitest.Window(t, view, x.w, x.h)
			for _, c := range x.click {
				nuitest.Click(t, tt, nui.T(c))
			}
			nuitest.Shot(t, tt, dir, "plan-"+x.name)
		})
	}
}
