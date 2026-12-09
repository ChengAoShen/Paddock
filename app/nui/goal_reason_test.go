package nui

import (
	"testing"

	"paddock/app/client"
)

// A goal's reason in words, the agent's own after it, in both languages.
func TestGoalReasonText(t *testing.T) {
	t.Cleanup(func() { SetLang("en") })
	unconfirmed := &client.Goal{Status: client.GoalPaused, Reason: client.GoalReasonUnconfirmed}
	blocked := &client.Goal{Status: client.GoalFailed, Reason: client.GoalReasonBlocked, Note: "no key"}
	SetLang("en")
	if got := GoalReasonText(unconfirmed); got != "The agent stopped without saying the goal was met" {
		t.Errorf("unconfirmed = %q", got)
	}
	if got := GoalReasonText(blocked); got != "The agent says it cannot go on: no key" {
		t.Errorf("blocked = %q", got)
	}
	SetLang("zh")
	if got := GoalReasonText(unconfirmed); got != "Agent 停下了，但没有说目标已达成" {
		t.Errorf("unconfirmed in zh = %q", got)
	}
	if got := GoalReasonText(blocked); got != "Agent 说无法继续：no key" {
		t.Errorf("blocked in zh = %q", got)
	}
	check := &client.Goal{Status: client.GoalPaused, Reason: client.GoalReasonCheck, Note: "FAIL: TestQuota"}
	if got := GoalReasonText(check); got != "Agent 说已完成，但检查没有通过：FAIL: TestQuota" {
		t.Errorf("check in zh = %q", got)
	}
	SetLang("en")
	if got := GoalReasonText(check); got != "The check failed after the agent said it was done: FAIL: TestQuota" {
		t.Errorf("check = %q", got)
	}
	if GoalReasonText(&client.Goal{Status: client.GoalRunning}) != "" || GoalReasonText(nil) != "" {
		t.Error("a goal without a reason has words")
	}
}
