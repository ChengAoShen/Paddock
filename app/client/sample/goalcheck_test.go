package sample

import (
	"context"
	"testing"

	"paddock/app/client"
)

// The sample takes a goal's check too.
func TestMockGoalCheck(t *testing.T) {
	ctx := context.Background()
	m := New(false)
	if err := m.ControlGoal(ctx, "a-flaky", client.GoalSet, "fix it", "make test"); err != nil {
		t.Fatal(err)
	}
	if d, _ := m.Session(ctx, "a-flaky"); d.Goal == nil || d.Goal.Check != "make test" {
		t.Errorf("sample goal %+v", d.Goal)
	}
}
