package team

import "testing"

func TestApprovalEscalatedAccessor(t *testing.T) {
	e := newEnv(t)
	if e.h.ApprovalEscalated("x") {
		t.Fatal("escalated before anything")
	}
	e.h.escMu.Lock()
	e.h.escalated = map[string]bool{"x": true}
	e.h.escMu.Unlock()
	if !e.h.ApprovalEscalated("x") || e.h.ApprovalEscalated("y") {
		t.Fatal("accessor does not follow the escalated set")
	}
}
