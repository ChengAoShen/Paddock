package client

import (
	"strings"
	"testing"
	"time"
)

// The leads with no name of their own are 负责人, 负责人 2, … in a project,
// the oldest first; a name given stays, and is not used twice.
func TestNameLeads(t *testing.T) {
	SetLanguage("zh", false)
	defer SetLanguage("en", false)
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	w := &Workspace{
		Tasks: []Task{{ID: "t1", ProjectID: "p", Title: "hi"}, {ID: "t2", ProjectID: "p"}, {ID: "t3", ProjectID: "p"}, {ID: "t4", ProjectID: "q"}, {ID: "t5", ProjectID: "q"}},
		Agents: []Agent{
			{ID: "new", TaskID: "t1", Role: RoleLead, Name: "负责人", NameSource: "system", Started: day(3)},
			{ID: "old", TaskID: "t2", Role: RoleLead, Name: "主控", NameSource: "system", Started: day(1)},
			{ID: "mine", TaskID: "t3", Role: RoleLead, Name: "Travel Award", NameSource: "user", Started: day(2)},
			{ID: "worker", TaskID: "t3", ParentID: "mine", Role: RoleWorker, Name: "后端"},
			{ID: "given", TaskID: "t4", Role: RoleLead, Name: "负责人", NameSource: "user", Started: day(2)},
			{ID: "other", TaskID: "t5", Role: RoleLead, Name: "lead", Started: day(1)},
		},
	}
	want := "负责人 2|负责人|Travel Award|后端|负责人|负责人 2"
	for range 2 { // again changes nothing
		NameLeads(w)
		var got []string
		for _, a := range w.Agents {
			got = append(got, a.Name)
		}
		if strings.Join(got, "|") != want {
			t.Fatalf("got %q", got)
		}
	}
}
