package nui

import "paddock/app/client"

// The plan page's rule editor, opened from other pages (the board's
// "Automate after…", New task's automatic-rule card, a conversation's
// "When done, automatically…"). Pages do not import each other
// (kit_guard_test.go): they leave the rule here and go to the plan.

type pendingRule struct{ rule *client.AutoRule }

func pendingRuleOf(a *App) *pendingRule { return StateOf[pendingRule](a, "plan.pending-rule", nil) }

// EditRule opens the plan page's rule editor on r (a new rule when r.ID
// is empty): it goes to /plan?tab=rules, where the editor opens.
func EditRule(a *App, r client.AutoRule) {
	pendingRuleOf(a).rule = &r
	a.Go("/plan?tab=rules")
}

// TakePendingRule is the rule EditRule left, once: the plan page takes it
// whether or not it may edit there, so it does not open later by itself.
func TakePendingRule(a *App) (client.AutoRule, bool) {
	s := pendingRuleOf(a)
	if s.rule == nil {
		return client.AutoRule{}, false
	}
	r := *s.rule
	s.rule = nil
	return r, true
}
