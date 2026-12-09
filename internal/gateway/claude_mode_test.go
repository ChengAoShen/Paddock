package gateway

import (
	"testing"

	"paddock/internal/claudebridge"
	"paddock/internal/providers"
)

type modeProv struct {
	providers.Provider
	m  claudebridge.RunMode
	ok bool
}

func (p modeProv) RunMode(*providers.Account) (claudebridge.RunMode, bool) { return p.m, p.ok }

func TestRunStatus(t *testing.T) {
	a := &providers.Account{ID: "a"}
	if runStatus(modeProv{}, a) != nil {
		t.Fatal("an account with no run yet has a status")
	}
	s := runStatus(modeProv{m: claudebridge.RunMode{Mode: claudebridge.ModePrint, Why: "the interactive mode didn't start: x", Version: "2.1.340"}, ok: true}, a)
	if s == nil || s.Mode != "print" || s.Note != claudebridge.NotePrint || s.Version != "2.1.340" {
		t.Fatalf("%+v", s)
	}
	s = runStatus(modeProv{m: claudebridge.RunMode{Mode: claudebridge.ModeInteractive, Why: "no tap"}, ok: true}, a)
	if s == nil || s.Note != "" {
		t.Fatalf("%+v", s)
	}
}
