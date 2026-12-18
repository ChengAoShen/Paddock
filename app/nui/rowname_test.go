package nui_test

import (
	"testing"

	"paddock/app/client"
	"paddock/app/nui"
)

// The Hub names a lead "lead": a conversation row and its menu say it in
// the views' language; a name of its own stays.
func TestRowNameLead(t *testing.T) {
	nui.SetLang("zh")
	defer nui.SetLang("en")
	lead := client.ConversationRow{ID: "s1", Name: "lead", Role: client.RoleLead, Origin: "handoff"}
	if got := nui.RowName(lead); got != "负责人" {
		t.Fatalf("row %q", got)
	}
	if got := nui.NodeOfRow(lead).Name; got != "负责人" {
		t.Fatalf("menu %q", got)
	}
	if got := nui.RowName(client.ConversationRow{ID: "s2", Name: "计算", Role: client.RoleWorker}); got != "计算" {
		t.Fatalf("own name %q", got)
	}
}
