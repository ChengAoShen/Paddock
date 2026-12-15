package agentd

import (
	"context"
	"encoding/json"
	"testing"
)

// Each Bot's row of the grants table says what the old role checks said:
// side threads and advisors start read-only and get no team tools; the
// secretary has its own tools and its notes; side threads and the
// secretary are in no list unless asked; none of them asks anyone, sleeps
// or counts as a teammate. An ordinary session has no row.
func TestGrantsTable(t *testing.T) {
	for _, c := range []struct {
		meta                                    Meta
		kind                                    string
		readOnly, ownTools, noTeamTools, hidden bool
		listParam                               string
	}{
		{Meta{SideOf: "p"}, GrantSide, true, false, true, true, "side"},
		{Meta{Role: RoleSecretary}, RoleSecretary, false, true, false, true, "secretary"},
		{Meta{Role: RoleAdvisor}, RoleAdvisor, true, false, true, false, ""},
	} {
		g := GrantsOf(c.meta)
		if g.Kind != c.kind || g.ReadOnly != c.readOnly || g.OwnTools != c.ownTools || g.NoTeamTools != c.noTeamTools ||
			g.Hidden != c.hidden || g.ListParam != c.listParam {
			t.Errorf("%+v: %+v", c.meta, g)
		}
		if !g.AsksNoOne || !g.NoQuestions || !g.NoModeChange || !g.NotInTeamStatus || !g.IsBot() {
			t.Errorf("%s: a Bot asks no one, is no teammate: %+v", c.kind, g)
		}
		if g.NoSleep != (c.kind == RoleSecretary) {
			t.Errorf("%s: only the secretary never sleeps: %+v", c.kind, g)
		}
	}
	if g := GrantsOf(Meta{Role: "lead"}); g.IsBot() || g.AsksNoOne || g.Hidden || g.ReadOnly {
		t.Errorf("an ordinary session has no grants: %+v", g)
	}
	// The role decides before a side thread's parent (as the old switch did).
	if g := GrantsOf(Meta{Role: RoleSecretary, SideOf: "p"}); g.Kind != RoleSecretary {
		t.Errorf("role first: %+v", g)
	}
}

// A standing grant (ByGrant) only confirms the secretary's proposals,
// and only of kinds its row of the grants table may be granted.
func TestAnswerPolicyByGrant(t *testing.T) {
	ext := func(context.Context, Approval, AnswerRequest) (Resolution, error) { return Resolution{}, nil }
	item := func(proposal string) Approval {
		return Approval{ID: "p", Type: ApprovalConfirm, Proposal: json.RawMessage(proposal), ext: ext}
	}
	ok := item(`{"type":"work","proposed_by":"secretary","work":{"steps":[{"action":"team"},{"action":"delegate"}]}}`)
	if err := AnswerPolicy(ok, ByGrant, "", "confirm"); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		a        Approval
		decision string
	}{
		"dismiss":        {ok, "dismiss"},
		"a rule":         {item(`{"type":"rule","proposed_by":"secretary","rule":{}}`), "confirm"},
		"an approval":    {item(`{"type":"work","proposed_by":"secretary","work":{"steps":[{"action":"approval"}]}}`), "confirm"},
		"a stop":         {item(`{"type":"work","proposed_by":"secretary","work":{"steps":[{"action":"team"},{"action":"stop"}]}}`), "confirm"},
		"the person's":   {item(`{"type":"work","proposed_by":"person-quick","work":{"steps":[{"action":"team"}]}}`), "confirm"},
		"a permission":   {Approval{ID: "x", Type: ApprovalPermission}, "confirm"},
		"not a proposal": {Approval{ID: "x", Type: ApprovalConfirm, Proposal: ok.Proposal}, "confirm"},
	} {
		if err := AnswerPolicy(c.a, ByGrant, "", c.decision); err == nil {
			t.Errorf("%s: a grant answered it", name)
		}
	}
}
